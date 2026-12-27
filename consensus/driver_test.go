package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestFourValidatorDriverReachesDurableQuorumCommit(t *testing.T) {
	const chainID = "driver-test"
	blockHash:=strings.Repeat("a",64)
	privateKeys := make([]ed25519.PrivateKey, 4)
	validators := make([]Validator, 4)
	for i := range validators {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		privateKeys[i] = priv
		validators[i] = Validator{PublicKey:pub, Power:1}
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	drivers := make([]*Driver, 4)
	for i := range drivers {
		dir := filepath.Join(t.TempDir(), "validator")
		drivers[i], err = OpenDriver(DriverConfig{ChainID:chainID, Height:1,
			ValidatorSet:set, PrivateKey:privateKeys[i],
			EnginePath:filepath.Join(dir,"engine.json"),
			SignerJournalPath:filepath.Join(dir,"signer.jsonl"),
			ValidateBlock:func(hash string)error{if hash!=blockHash{t.Fatalf("unexpected hash %q",hash)};return nil}})
		if err != nil { t.Fatal(err) }
		defer drivers[i].Close()
	}
	proposer := set.Proposer(1,0)
	proposerIndex := -1
	for i,key := range privateKeys { if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerIndex=i} }
	if proposerIndex<0 { t.Fatal("proposer key not found") }
	proposal, proposerVote, err := drivers[proposerIndex].Propose(blockHash)
	if err != nil { t.Fatal(err) }
	prevotes := make([]Vote,0,4)
	prevotes=append(prevotes,proposerVote)
	for i,d := range drivers {
		if i==proposerIndex { continue }
		v,err:=d.HandleProposal(proposal);if err!=nil{t.Fatal(err)}
		prevotes=append(prevotes,v)
	}
	precommits := make([]Vote,0,4)
	// Deliver each prevote to every other validator. The first quorum causes
	// each validator to persist and return exactly one precommit.
	for i,v := range prevotes {
		for j,d := range drivers {
			if i==j { continue }
			out,_,err:=d.HandleVote(v)
			if err!=nil && err!=ErrDuplicateVote { t.Fatalf("validator %d prevote: %v",j,err) }
			if out!=nil { precommits=append(precommits,*out) }
		}
	}
	// A validator may only emit once; deduplicate by validator identity.
	unique:=map[string]Vote{}
	for _,v:=range precommits { unique[string(v.ValidatorPublicKey)]=v }
	if len(unique)<3 { t.Fatalf("expected at least 3 precommits, got %d",len(unique)) }
	var committed int
	for _,v:=range unique {
		for _,d:=range drivers {
			_,action,err:=d.HandleVote(v)
			if err==nil && action.Kind==ActionCommit { committed++ }
		}
	}
	if committed==0 { t.Fatal("no validator reached quorum commit") }
	for _,d:=range drivers {
		s:=d.Snapshot()
		if s.CommittedHash!=blockHash { t.Fatalf("validator did not commit: %+v",s) }
		if err:=d.Reconcile(1,blockHash);err!=nil{t.Fatalf("commit reconciliation: %v",err)}
	}
	certificate,err:=drivers[0].CommitCertificate()
	if err!=nil{t.Fatalf("durable commit certificate unavailable: %v",err)}
	if err:=certificate.Verify(set);err!=nil{t.Fatalf("durable commit certificate invalid: %v",err)}
	if certificate.BlockHash!=blockHash || len(certificate.Votes)<3{t.Fatalf("wrong durable commit certificate: %+v",certificate)}
	if _,err:=certificate.Digest();err!=nil{t.Fatalf("commit certificate digest: %v",err)}
	// Late relayed precommits must produce an idempotent commit action rather
	// than dropping the callback with ErrAlreadyCommitted.
	for _,v:=range unique {
		_,action,err:=drivers[0].HandleVote(v)
		if err!=nil || action.Kind!=ActionCommit || action.BlockHash!=blockHash {
			t.Fatalf("late matching precommit was not idempotent: action=%+v err=%v",action,err)
		}
	}
}

func TestDriverRejectsNonValidatorKey(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	_,other,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	set,err:=NewValidatorSet([]Validator{{PublicKey:pub,Power:1}});if err!=nil{t.Fatal(err)}
	_,err=OpenDriver(DriverConfig{ChainID:"x",Height:1,ValidatorSet:set,PrivateKey:other,
		EnginePath:filepath.Join(t.TempDir(),"engine"),SignerJournalPath:filepath.Join(t.TempDir(),"signer"),
		ValidateBlock:func(string)error{return nil}})
	if err!=ErrNotValidator { t.Fatalf("expected ErrNotValidator, got %v (priv %d)",err,len(priv)) }
}

 
func TestEarlyPrecommitsAreRetainedUntilMatchingLockIsEstablished(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	engine, err := NewRoundEngine("early-precommit-test", 1, set)
	if err != nil { t.Fatal(err) }
	proposer := set.Proposer(1, 0)
	var proposerKey ed25519.PrivateKey
	for _, key := range keys { if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerKey = key } }
	if proposerKey == nil { t.Fatal("proposer key not found") }
	proposal := Proposal{ChainID:"early-precommit-test", Height:1, Round:0, BlockHash:"block-early", ValidRound:-1}
	if err := SignProposal(&proposal, proposerKey); err != nil { t.Fatal(err) }
	if err := engine.AcceptProposal(proposal, func(string) error { return nil }); err != nil { t.Fatal(err) }

	// Deliver a full precommit quorum before this engine has a prevote lock.
	for i := 0; i < 3; i++ {
		vote := Vote{ChainID:"early-precommit-test", Height:1, Round:0, Step:Precommit, BlockHash:"block-early"}
		if err := SignVote(&vote, keys[i]); err != nil { t.Fatal(err) }
		if action, err := engine.AddVote(vote); err != nil || action.Kind != ActionNone {
			t.Fatalf("early precommit should be retained but not counted: action=%+v err=%v", action, err)
		}
	}
	if engine.CommittedBlock() != "" { t.Fatal("engine committed before establishing a prevote lock") }

	for i := 0; i < 3; i++ {
		vote := Vote{ChainID:"early-precommit-test", Height:1, Round:0, Step:Prevote, BlockHash:"block-early"}
		if err := SignVote(&vote, keys[i]); err != nil { t.Fatal(err) }
		action, err := engine.AddVote(vote)
		if err != nil { t.Fatal(err) }
		if i == 2 {
			if action.Kind != ActionCommit || action.BlockHash != "block-early" {
				t.Fatalf("matching pending precommit quorum was not applied after lock: %+v", action)
			}
		}
	}
	if engine.CommittedBlock() != "block-early" { t.Fatal("pending precommits were not committed after lock") }
}

 
func TestDurableRecoveryRetainsEarlyPrecommits(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	path := filepath.Join(t.TempDir(), "engine.json")
	engine, err := OpenDurableRoundEngine(path, "early-precommit-durable-test", 1, set)
	if err != nil { t.Fatal(err) }
	proposer := set.Proposer(1, 0)
	var proposerKey ed25519.PrivateKey
	for _, key := range keys { if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerKey = key } }
	if proposerKey == nil { t.Fatal("proposer key not found") }
	proposal := Proposal{ChainID:"early-precommit-durable-test", Height:1, Round:0, BlockHash:"block-durable", ValidRound:-1}
	if err := SignProposal(&proposal, proposerKey); err != nil { t.Fatal(err) }
	if err := engine.AcceptProposal(proposal, func(string) error { return nil }); err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		v := Vote{ChainID:proposal.ChainID, Height:1, Round:0, Step:Precommit, BlockHash:proposal.BlockHash}
		if err := SignVote(&v, keys[i]); err != nil { t.Fatal(err) }
		if _, err := engine.AddVote(v); err != nil { t.Fatal(err) }
	}
	reopened, err := OpenDurableRoundEngine(path, proposal.ChainID, 1, set)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		v := Vote{ChainID:proposal.ChainID, Height:1, Round:0, Step:Prevote, BlockHash:proposal.BlockHash}
		if err := SignVote(&v, keys[i]); err != nil { t.Fatal(err) }
		action, err := reopened.AddVote(v)
		if err != nil { t.Fatal(err) }
		if i == 2 && (action.Kind != ActionCommit || action.BlockHash != proposal.BlockHash) {
			t.Fatalf("recovered early precommit quorum did not commit: %+v", action)
		}
	}
}


func TestDriverCastsNilPrevoteAndEmitsNilPrecommit(t *testing.T) {
	keys := make([]ed25519.PrivateKey, 4)
	validators := make([]Validator, 4)
	for i := range validators {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i], validators[i] = priv, Validator{PublicKey:pub, Power:1}
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	local := 0
	dir := t.TempDir()
	driver, err := OpenDriver(DriverConfig{ChainID:"nil-driver-test", Height:1, ValidatorSet:set,
		PrivateKey:keys[local], EnginePath:filepath.Join(dir,"engine.json"),
		SignerJournalPath:filepath.Join(dir,"signer.jsonl"), ValidateBlock:func(string)error{return nil}})
	if err != nil { t.Fatal(err) }
	defer driver.Close()
	localPrevote, localPrecommit, err := driver.PrevoteNil()
	if err != nil { t.Fatal(err) }
	if !localPrevote.IsNil() || localPrevote.Step != Prevote || localPrecommit != nil {
		t.Fatalf("unexpected local nil-vote response: %+v / %+v", localPrevote, localPrecommit)
	}
	var generated *Vote
	for i := 1; i < 3; i++ {
		remote := Vote{ChainID:"nil-driver-test", Height:1, Round:0, Step:Prevote}
		if err := SignVote(&remote, keys[i]); err != nil { t.Fatal(err) }
		out, action, err := driver.HandleVote(remote)
		if err != nil { t.Fatalf("handle remote nil prevote: %v", err) }
		if i == 2 {
			if action.Kind != ActionNone || out == nil || !out.IsNil() || out.Step != Precommit {
				t.Fatalf("nil prevote quorum did not emit nil precommit: out=%+v action=%+v", out, action)
			}
			generated = out
		}
	}
	if generated == nil { t.Fatal("nil precommit was not generated") }
	if err := generated.Verify(set); err != nil { t.Fatalf("generated nil precommit signature invalid: %v", err) }
	if snapshot := driver.Snapshot(); snapshot.CommittedHash != "" || snapshot.LockedHash != "" {
		t.Fatalf("nil votes changed safety state: %+v", snapshot)
	}
}


func TestDriverTimeoutIncludesPersistedLockQuorumProof(t *testing.T) {
	const chainID = "driver-lock-proof-test"
	keys := make([]ed25519.PrivateKey, 4)
	validators := make([]Validator, 4)
	for i := range validators {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = priv
		validators[i] = Validator{PublicKey:pub, Power:1}
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	proposer := set.Proposer(1,0)
	var localKey ed25519.PrivateKey
	for _, key := range keys { if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { localKey = key; break } }
	dir := t.TempDir()
	driver, err := OpenDriver(DriverConfig{ChainID:chainID, Height:1, ValidatorSet:set, PrivateKey:localKey,
		EnginePath:filepath.Join(dir,"engine.json"), SignerJournalPath:filepath.Join(dir,"signer.jsonl"),
		ValidateBlock:func(string)error{return nil}})
	if err != nil { t.Fatal(err) }
	defer driver.Close()
	proposal, _, err := driver.Propose("block-proof")
	if err != nil { t.Fatal(err) }
	delivered := 0
	for _, key := range keys {
		if string(key.Public().(ed25519.PublicKey)) == string(localKey.Public().(ed25519.PublicKey)) { continue }
		v := Vote{ChainID:chainID, Height:1, Round:0, Step:Prevote, BlockHash:"block-proof"}
		if err := SignVote(&v,key); err != nil { t.Fatal(err) }
		if _, _, err := driver.HandleVote(v); err != nil { t.Fatalf("handle prevote: %v",err) }
		delivered++
		if delivered == 2 { break }
	}
	if got := driver.Snapshot(); got.LockedHash != "block-proof" || got.LockedRound != 0 {
		t.Fatalf("driver did not establish expected lock: %+v",got)
	}
	timeout, _, advanced, err := driver.Timeout()
	if err != nil { t.Fatal(err) }
	if advanced { t.Fatal("one timeout unexpectedly advanced round") }
	if err := timeout.Verify(set,chainID,1); err != nil { t.Fatalf("driver timeout lacks valid lock proof: %v",err) }
	if len(timeout.LockProof) < 3 { t.Fatalf("timeout proof too small: %d",len(timeout.LockProof)) }
	_ = proposal
}

func TestDriverVoteEvidenceIncludesExactValidatorSetSnapshot(t *testing.T){
	const chainID="driver-evidence-snapshot"
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]Validator,4)
	for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=Validator{PublicKey:pub,Power:uint64(i+1)}}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	proposer:=set.Proposer(1,0);proposerIndex:=-1
	for i,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerIndex=i;break}}
	if proposerIndex<0{t.Fatal("deterministic proposer key not found")}
	dir:=t.TempDir()
	driver,err:=OpenDriver(DriverConfig{ChainID:chainID,Height:1,ValidatorSet:set,PrivateKey:keys[proposerIndex],EnginePath:filepath.Join(dir,"engine.json"),SignerJournalPath:filepath.Join(dir,"signer.log"),ValidateBlock:func(string)error{return nil}})
	if err!=nil{t.Fatal(err)};defer driver.Close()
	blockHash:=strings.Repeat("a",64)
	if _,_,err:=driver.Propose(blockHash);err!=nil{t.Fatalf("create accepted proposal: %v",err)}
	equivocator:=(proposerIndex+1)%len(keys)
	first:=Vote{ChainID:chainID,Height:1,Round:0,Step:Prevote,BlockHash:blockHash}
	second:=Vote{ChainID:chainID,Height:1,Round:0,Step:Prevote,BlockHash:strings.Repeat("b",64)}
	if err:=SignVote(&first,keys[equivocator]);err!=nil{t.Fatal(err)}
	if err:=SignVote(&second,keys[equivocator]);err!=nil{t.Fatal(err)}
	if _,_,err=driver.HandleVote(first);err!=nil{t.Fatalf("record first vote: %v",err)}
	if _,_,err=driver.HandleVote(second);err!=ErrEquivocation{t.Fatalf("conflicting vote error = %v",err)}
	evidence:=driver.VoteEvidence()
	if len(evidence)!=1||len(evidence[0].ValidatorSet)!=set.Len()||evidence[0].ValidatorSetFingerprint!=set.Fingerprint(){t.Fatalf("missing validator-set snapshot: %+v",evidence)}
	if err:=evidence[0].Verify(set,chainID,1);err!=nil{t.Fatalf("snapshot evidence did not verify: %v",err)}
	reportEvidence:=driver.DoubleSignReportEvidence()
	if len(reportEvidence)!=1{t.Fatalf("report-ready evidence count = %d",len(reportEvidence))}
	encoded,err:=json.Marshal(reportEvidence[0]);if err!=nil{t.Fatal(err)}
	var decoded economics.DoubleSignEvidence
	if err=json.Unmarshal(encoded,&decoded);err!=nil{t.Fatalf("CLI evidence JSON decode failed: %v",err)}
	if err=economics.VerifyDoubleSignEvidence(decoded,chainID,2);err!=nil{t.Fatalf("CLI evidence JSON did not preserve verifiable offence: %v",err)}

}

func TestDriverImportsAndRecoversVerifiedCommitCertificate(t *testing.T) {
	const chainID="driver-import-certificate"
	blockHash:=strings.Repeat("c",64)
	keys:=make([]ed25519.PrivateKey,4)
	validators:=make([]Validator,4)
	for i:=range keys {
		pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		keys[i]=priv;validators[i]=Validator{PublicKey:pub,Power:1}
	}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	votes:=make([]Vote,0,3)
	for i:=0;i<3;i++ {
		vote:=Vote{ChainID:chainID,Height:1,Round:2,Step:Precommit,BlockHash:blockHash}
		if err=SignVote(&vote,keys[i]);err!=nil{t.Fatal(err)}
		votes=append(votes,vote)
	}
	certificate,err:=BuildCommitCertificate(votes,set,chainID,1,2,blockHash);if err!=nil{t.Fatal(err)}
	dir:=t.TempDir()
	cfg:=DriverConfig{ChainID:chainID,Height:1,ValidatorSet:set,PrivateKey:keys[0],EnginePath:filepath.Join(dir,"engine.json"),SignerJournalPath:filepath.Join(dir,"signer.jsonl"),ValidateBlock:func(string)error{return nil}}
	driver,err:=OpenDriver(cfg);if err!=nil{t.Fatal(err)}
	if err=driver.AcceptCommitCertificate(certificate);err!=nil{t.Fatalf("import verified certificate: %v",err)}
	if got:=driver.Snapshot();got.CommittedHash!=blockHash||got.LockedHash!=blockHash{t.Fatalf("certificate was not durably applied: %+v",got)}
	if err=driver.Close();err!=nil{t.Fatal(err)}
	reopened,err:=OpenDriver(cfg);if err!=nil{t.Fatal(err)}
	defer reopened.Close()
	if got:=reopened.Snapshot();got.CommittedHash!=blockHash||got.LockedHash!=blockHash{t.Fatalf("imported finality did not survive restart: %+v",got)}
	restored,err:=reopened.CommitCertificate();if err!=nil{t.Fatal(err)}
	if restored.BlockHash!=blockHash||restored.Round!=2{t.Fatalf("wrong recovered certificate: %+v",restored)}
}
