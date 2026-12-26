package consensus

import (
 "bufio"
 "crypto/ed25519"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "sort"
 "strings"
 "sync"
)

var ErrDoubleSign = errors.New("refusing to sign a conflicting vote")
var ErrSignerClosed = errors.New("signer guard is closed")

// SignerGuard persists a validator decision before returning its vote signature.
type SignerGuard struct {
 mu sync.Mutex
 file *os.File
 chainID string
 privateKey ed25519.PrivateKey
 publicKey ed25519.PublicKey
 decisions map[string]string
 closed bool
}

type signerDecision struct {
 Version int
 ChainID string
 PublicKey string
 Height uint64
 Round uint64
 Step Step
 BlockHash string
	LockedRound int64
	LockedHash string
}

func signerDecisionKey(height, round uint64, step Step) string { return fmt.Sprintf("%d/%d/%d",height,round,step) }
func timeoutDecisionValue(lockedRound int64, lockedHash string) string { return fmt.Sprintf("__GENESIS_TIMEOUT__/%d/%s", lockedRound, lockedHash) }

func OpenSignerGuard(path, chainID string, privateKey ed25519.PrivateKey) (*SignerGuard,error) {
 if path=="" || chainID=="" || len(privateKey)!=ed25519.PrivateKeySize { return nil,ErrInvalidVote }
 key:=append(ed25519.PrivateKey(nil),privateKey...)
 pub:=append(ed25519.PublicKey(nil),key.Public().(ed25519.PublicKey)... )
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR|os.O_APPEND,0600); if err!=nil{return nil,err}
 if err=f.Chmod(0600);err!=nil{f.Close();return nil,err}
 g:=&SignerGuard{file:f,chainID:chainID,privateKey:key,publicKey:pub,decisions:make(map[string]string)}
 if err=g.recover();err!=nil{f.Close();return nil,err}
 return g,nil
}

func (g *SignerGuard) recover() error {
 if _,err:=g.file.Seek(0,0);err!=nil{return err}
 scanner:=bufio.NewScanner(g.file);scanner.Buffer(make([]byte,4096),64*1024)
 line:=0
 for scanner.Scan(){
  line++;var d signerDecision
  if err:=json.Unmarshal(scanner.Bytes(),&d);err!=nil{return fmt.Errorf("signer journal line %d corrupt: %w",line,err)}
  if d.ChainID!=g.chainID || d.PublicKey!=hex.EncodeToString(g.publicKey) || d.Height==0 || (d.Step!=Prevote && d.Step!=Precommit && d.Step!=TimeoutStep && d.Step!=ProposalStep) || (d.Step==TimeoutStep && (d.Version!=2 || d.BlockHash!="__GENESIS_TIMEOUT__" || d.LockedRound < -1 || (d.LockedRound==-1 && d.LockedHash!="") || (d.LockedRound>=0 && (d.LockedHash=="" || uint64(d.LockedRound)>d.Round)))) {return fmt.Errorf("signer journal line %d has incompatible context",line)}
  if d.Step==ProposalStep {
   digest, decodeErr := hex.DecodeString(strings.TrimPrefix(d.BlockHash,"GENESIS-PROPOSAL/"))
   if d.Version!=0 || !strings.HasPrefix(d.BlockHash,"GENESIS-PROPOSAL/") || decodeErr!=nil || len(digest)!=sha256.Size {
    return fmt.Errorf("signer journal line %d has invalid proposal decision",line)
   }
  }
  k:=signerDecisionKey(d.Height,d.Round,d.Step)
  value := d.BlockHash
  if d.Step == TimeoutStep { value = timeoutDecisionValue(d.LockedRound, d.LockedHash) }
  if old,ok:=g.decisions[k];ok && old!=value{return fmt.Errorf("conflicting signer journal decisions at line %d",line)}
  g.decisions[k]=value
 }
 if err:=scanner.Err();err!=nil{return fmt.Errorf("read signer journal: %w",err)}
 _,err:=g.file.Seek(0,2);return err
}

// SignProposalDecision persists the exact proposal payload before exposing its signature.
// A validator therefore cannot sign two different proposals for one height and round,
 // including after a process restart.
func (g *SignerGuard) SignProposalDecision(proposal *Proposal) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed { return ErrSignerClosed }
	if proposal == nil || proposal.ChainID != g.chainID || proposal.Height == 0 { return ErrInvalidProposal }
	candidate := cloneProposalValue(*proposal)
	if err := SignProposal(&candidate, g.privateKey); err != nil { return err }
	digest := sha256.Sum256(candidate.signingBytes())
	decision := "GENESIS-PROPOSAL/" + hex.EncodeToString(digest[:])
	key := signerDecisionKey(candidate.Height, candidate.Round, ProposalStep)
	if old, ok := g.decisions[key]; ok && old != decision { return ErrDoubleSign }
	if _, ok := g.decisions[key]; !ok {
		record := signerDecision{ChainID:g.chainID, PublicKey:hex.EncodeToString(g.publicKey),
			Height:candidate.Height, Round:candidate.Round, Step:ProposalStep, BlockHash:decision}
		data, err := json.Marshal(record); if err != nil { return err }
		data = append(data, byte('\n'))
		n, err := g.file.Write(data); if err != nil { return err }
		if n != len(data) { return errors.New("short signer journal write") }
		if err = g.file.Sync(); err != nil { return err }
		g.decisions[key] = decision
	}
	*proposal = candidate
	return nil
}

// SignVote permits exact retries but refuses a conflicting block at the same height/round/step.
func (g *SignerGuard) SignVote(height,round uint64,step Step,blockHash string)(Vote,error){
 g.mu.Lock();defer g.mu.Unlock()
 if g.closed{return Vote{},ErrSignerClosed}
 v:=Vote{ChainID:g.chainID,Height:height,Round:round,Step:step,BlockHash:blockHash,ValidatorPublicKey:append(ed25519.PublicKey(nil),g.publicKey...)}
 if err:=v.validateFields();err!=nil{return Vote{},err}
 k:=signerDecisionKey(height,round,step)
 if old,ok:=g.decisions[k];ok && old!=blockHash{return Vote{},ErrDoubleSign}
 if _,ok:=g.decisions[k];!ok{
  d:=signerDecision{ChainID:g.chainID,PublicKey:hex.EncodeToString(g.publicKey),Height:height,Round:round,Step:step,BlockHash:blockHash}
  data,err:=json.Marshal(d);if err!=nil{return Vote{},err};data=append(data,byte('\n'))
  n,err:=g.file.Write(data);if err!=nil{return Vote{},err};if n!=len(data){return Vote{},errors.New("short signer journal write")}
  if err=g.file.Sync();err!=nil{return Vote{},err};g.decisions[k]=blockHash
 }
 if err:=SignVote(&v,g.privateKey);err!=nil{return Vote{},err};return v,nil
}

func (g *SignerGuard) Close()error{
 g.mu.Lock();defer g.mu.Unlock();if g.closed{return nil};g.closed=true
 for i:=range g.privateKey{g.privateKey[i]=0};g.privateKey=nil
 return g.file.Close()
}

// SignTimeout durably records the local validator's timeout decision before
// returning its signature. A validator cannot later sign a conflicting timeout
// context at the same height and round.
func (g *SignerGuard) SignTimeout(height, round uint64, lockedHash string, lockedRound int64) (TimeoutMessage, error) { return g.SignTimeoutWithProof(height, round, lockedHash, lockedRound, nil, nil) }

// SignTimeoutWithProof durably records and signs the exact quorum-backed lock proof.
func (g *SignerGuard) SignTimeoutWithProof(height, round uint64, lockedHash string, lockedRound int64, lockProof []Vote, set *ValidatorSet) (TimeoutMessage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed { return TimeoutMessage{}, ErrSignerClosed }
	if height == 0 || lockedRound < -1 || (lockedRound == -1 && (lockedHash != "" || len(lockProof) != 0)) || (lockedRound >= 0 && (lockedHash == "" || len(lockProof) == 0 || uint64(lockedRound) > round)) { return TimeoutMessage{}, ErrInvalidTimeout }
	lockProof = append([]Vote(nil), lockProof...)
	sort.Slice(lockProof, func(i,j int) bool { return string(lockProof[i].ValidatorPublicKey) < string(lockProof[j].ValidatorPublicKey) })
	seenProofSigners := make(map[string]struct{}, len(lockProof))
	for _, vote := range lockProof {
		id := string(vote.ValidatorPublicKey)
		if vote.ChainID != g.chainID || vote.Height != height || vote.Round != uint64(lockedRound) || vote.Step != Prevote || vote.BlockHash != lockedHash || len(vote.ValidatorPublicKey) != ed25519.PublicKeySize || len(vote.Signature) != ed25519.SignatureSize { return TimeoutMessage{}, ErrInvalidTimeout }
		if _, exists := seenProofSigners[id]; exists { return TimeoutMessage{}, ErrInvalidTimeout }; seenProofSigners[id] = struct{}{}
	}
	if lockedRound >= 0 {
		if set == nil { return TimeoutMessage{}, ErrInvalidTimeout }
		ok, err := set.HasQuorum(lockProof, g.chainID, height, uint64(lockedRound), Prevote, lockedHash)
		if err != nil || !ok { return TimeoutMessage{}, ErrInvalidTimeout }
	}
	const marker = "__GENESIS_TIMEOUT__"
	decisionValue := timeoutDecisionValue(lockedRound, lockedHash)
	k := signerDecisionKey(height, round, TimeoutStep)
	if old, ok := g.decisions[k]; ok && old != decisionValue { return TimeoutMessage{}, ErrDoubleSign }
	if _, ok := g.decisions[k]; !ok {
		d := signerDecision{Version:2, ChainID:g.chainID, PublicKey:hex.EncodeToString(g.publicKey),
			Height:height, Round:round, Step:TimeoutStep, BlockHash:marker, LockedRound:lockedRound, LockedHash:lockedHash}
		data, err := json.Marshal(d); if err != nil { return TimeoutMessage{}, err }
		data = append(data, byte('\n'))
		n, err := g.file.Write(data); if err != nil { return TimeoutMessage{}, err }
		if n != len(data) { return TimeoutMessage{}, errors.New("short signer journal write") }
		if err = g.file.Sync(); err != nil { return TimeoutMessage{}, err }
		g.decisions[k] = decisionValue
	}
	m := TimeoutMessage{ChainID:g.chainID, Height:height, Round:round, LockedRound:lockedRound, LockedHash:lockedHash, LockProof:make([]Vote,len(lockProof))}
	for i, vote := range lockProof { m.LockProof[i] = cloneVote(vote) }
	if err := SignTimeout(&m, g.privateKey); err != nil { return TimeoutMessage{}, err }
	return m, nil
}
