package economics

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"sort"
)

type SignedVoteEvidence struct {
	ChainID string `json:"chain_id"`
	Height uint64 `json:"height"`
	Round uint64 `json:"round"`
	Step uint8 `json:"step"`
	BlockHash string `json:"block_hash"`
	ValidatorPublicKey []byte `json:"validator_public_key"`
	Signature []byte `json:"signature"`
}

type ValidatorSetEntry struct {
	PublicKey []byte `json:"public_key"`
	Power uint64 `json:"power"`
}

type DoubleSignEvidence struct {
	First SignedVoteEvidence `json:"first"`
	Second SignedVoteEvidence `json:"second"`
	ValidatorSet []ValidatorSetEntry `json:"validator_set"`
	ValidatorSetFingerprint string `json:"validator_set_fingerprint"`
}

type SlashRecord struct {
	EvidenceID string `json:"evidence_id"`
	ValidatorPublicKey string `json:"validator_public_key"`
	Height uint64 `json:"height"`
	Round uint64 `json:"round"`
	Step uint8 `json:"step"`
	TotalSlashed uint64 `json:"total_slashed"`
	Burned uint64 `json:"burned"`
	Community uint64 `json:"community"`
	AppliedAtHeight uint64 `json:"applied_at_height"`
}

func appendEvidenceField(dst,value []byte) []byte {
	var size [4]byte
	binary.BigEndian.PutUint32(size[:],uint32(len(value)))
	dst=append(dst,size[:]...)
	return append(dst,value...)
}

func (v SignedVoteEvidence) signingBytes() []byte {
	out:=[]byte("GENESIS-CONSENSUS-VOTE-v0.3")
	out=appendEvidenceField(out,[]byte(v.ChainID))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:],v.Height);out=append(out,n[:]...)
	binary.BigEndian.PutUint64(n[:],v.Round);out=append(out,n[:]...)
	out=append(out,v.Step)
	out=appendEvidenceField(out,[]byte(v.BlockHash))
	out=appendEvidenceField(out,v.ValidatorPublicKey)
	return out
}

func (v SignedVoteEvidence) verify() error {
	if v.ChainID==""||len(v.ChainID)>256||v.Height==0||(v.Step!=1&&v.Step!=2)||
		len(v.ValidatorPublicKey)!=ed25519.PublicKeySize||len(v.Signature)!=ed25519.SignatureSize||
		len(v.BlockHash)!=64 {
		return ErrInvalidDoubleSignEvidence
	}
	raw,err:=hex.DecodeString(v.BlockHash)
	if err!=nil||hex.EncodeToString(raw)!=v.BlockHash||!ed25519.Verify(v.ValidatorPublicKey,v.signingBytes(),v.Signature) {
		return ErrInvalidDoubleSignEvidence
	}
	return nil
}

// CalculateValidatorSetFingerprint mirrors consensus.ValidatorSet.Fingerprint.
// Entries are sorted by public-key bytes before hashing.
func CalculateValidatorSetFingerprint(entries []ValidatorSetEntry)(string,error){
	if len(entries)==0||len(entries)>10000{return "",ErrInvalidDoubleSignEvidence}
	ordered:=make([]ValidatorSetEntry,len(entries));seen:=make(map[string]struct{},len(entries))
	var total uint64
	for i,entry:=range entries{
		if len(entry.PublicKey)!=ed25519.PublicKeySize||entry.Power==0{return "",ErrInvalidDoubleSignEvidence}
		key:=string(entry.PublicKey);if _,ok:=seen[key];ok{return "",ErrInvalidDoubleSignEvidence};seen[key]=struct{}{}
		if math.MaxUint64-total<entry.Power{return "",ErrArithmeticOverflow};total+=entry.Power
		ordered[i]=ValidatorSetEntry{PublicKey:append([]byte(nil),entry.PublicKey...),Power:entry.Power}
	}
	sort.Slice(ordered,func(i,j int)bool{return bytes.Compare(ordered[i].PublicKey,ordered[j].PublicKey)<0})
	h:=sha256.New();var n [8]byte
	for _,entry:=range ordered{_,_=h.Write(entry.PublicKey);binary.BigEndian.PutUint64(n[:],entry.Power);_,_=h.Write(n[:])}
	return hex.EncodeToString(h.Sum(nil)),nil
}

// VerifyDoubleSignEvidence verifies two independently signed votes from one
// validator for conflicting block hashes at the same chain, height, round,
// and consensus step. Evidence is valid only after that height has passed.
func VerifyDoubleSignEvidence(e DoubleSignEvidence,chainID string,atHeight uint64) error {
	a,b:=e.First,e.Second
	if a.verify()!=nil||b.verify()!=nil||a.ChainID!=chainID||b.ChainID!=chainID||
		a.Height!=b.Height||a.Round!=b.Round||a.Step!=b.Step||
		!bytes.Equal(a.ValidatorPublicKey,b.ValidatorPublicKey)||a.BlockHash==b.BlockHash||
		atHeight<=a.Height {
		return ErrInvalidDoubleSignEvidence
	}
	fingerprint,err:=CalculateValidatorSetFingerprint(e.ValidatorSet);if err!=nil||fingerprint!=e.ValidatorSetFingerprint{return ErrInvalidDoubleSignEvidence}
	member:=false;for _,validator:=range e.ValidatorSet{if bytes.Equal(validator.PublicKey,a.ValidatorPublicKey){member=true;break}}
	if !member{return ErrInvalidDoubleSignEvidence}
	return nil
}

func (e DoubleSignEvidence) ID() string {
	a,b:=e.First,e.Second
	if a.BlockHash>b.BlockHash { a,b=b,a }
	data:=[]byte("GENESIS-DOUBLE-SIGN-EVIDENCE-v1")
	data=appendEvidenceField(data,[]byte(a.ChainID))
	data=appendEvidenceField(data,[]byte(e.ValidatorSetFingerprint))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:],a.Height);data=append(data,n[:]...)
	binary.BigEndian.PutUint64(n[:],a.Round);data=append(data,n[:]...)
	data=append(data,a.Step)
	data=appendEvidenceField(data,a.ValidatorPublicKey)
	data=appendEvidenceField(data,[]byte(a.BlockHash))
	data=appendEvidenceField(data,a.Signature)
	data=appendEvidenceField(data,[]byte(b.BlockHash))
	data=appendEvidenceField(data,b.Signature)
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SlashDoubleSigner removes the configured fraction of every delegation and
// unbonding position belonging to the proven offender. Bonded stake is reduced
// before unbonding entries; burn and community accounting are committed in state.
func (s State) SlashDoubleSigner(e DoubleSignEvidence,policy Policy,chainID string,height uint64)(State,SlashResult,error) {
	if err:=VerifyDoubleSignEvidence(e,chainID,height);err!=nil{return State{},SlashResult{},err}
	if _,exists:=s.SlashRecords[e.ID()];exists{return State{},SlashResult{},ErrEvidenceAlreadyProcessed}
	if s.Height!=height||s.Validate()!=nil{return State{},SlashResult{},ErrInvalidDoubleSignEvidence}
	if err:=policy.Validate(0);err!=nil{return State{},SlashResult{},err}
	next:=s.clone()
	id:=e.ID()
	if next.SlashRecords==nil { next.SlashRecords=make(map[string]SlashRecord) }
	if _,exists:=next.SlashRecords[id];exists{return State{},SlashResult{},ErrEvidenceAlreadyProcessed}
	validator:=hex.EncodeToString(e.First.ValidatorPublicKey)
	var totalSlashed uint64
	owners:=make([]string,0,len(next.Delegations))
	for owner:=range next.Delegations { owners=append(owners,owner) }
	sort.Strings(owners)
	for _,owner:=range owners {
		bonded:=next.Delegations[owner][validator]
		unbonded:=uint64(0)
		for _,entry:=range next.Unbondings { if entry.Owner==owner&&hex.EncodeToString(entry.ValidatorPublicKey)==validator {
			if math.MaxUint64-unbonded<entry.Amount{return State{},SlashResult{},ErrArithmeticOverflow}
			unbonded+=entry.Amount
		} }
		if math.MaxUint64-bonded<unbonded{return State{},SlashResult{},ErrArithmeticOverflow}
		positionTotal:=bonded+unbonded
		if positionTotal==0 { continue }
		slashed,_,err:=SlashAmount(positionTotal,policy.SlashDoubleSignPPM)
		if err!=nil{return State{},SlashResult{},err}
		if math.MaxUint64-totalSlashed<slashed{return State{},SlashResult{},ErrArithmeticOverflow}
		totalSlashed+=slashed
		fromBonded:=slashed
		if fromBonded>bonded { fromBonded=bonded }
		if fromBonded>0 {
			remaining:=bonded-fromBonded
			if remaining==0 { delete(next.Delegations[owner],validator) } else { next.Delegations[owner][validator]=remaining }
			if len(next.Delegations[owner])==0 { delete(next.Delegations,owner) }
		}
		remainingSlash:=slashed-fromBonded
		if remainingSlash>0 {
			for i:=range next.Unbondings {
				entry:=&next.Unbondings[i]
				if entry.Owner!=owner||hex.EncodeToString(entry.ValidatorPublicKey)!=validator||remainingSlash==0 { continue }
				take:=entry.Amount
				if take>remainingSlash { take=remainingSlash }
				entry.Amount-=take
				remainingSlash-=take
			}
		}
	}
	filtered:=make([]UnbondingEntry,0,len(next.Unbondings))
	for _,entry:=range next.Unbondings { if entry.Amount>0 { filtered=append(filtered,entry) } }
	next.Unbondings=filtered
	burned,err:=mulDivFloor(totalSlashed,uint64(policy.SlashBurnPPM),PartsPerMillion)
	if err!=nil{return State{},SlashResult{},err}
	community:=totalSlashed-burned
	if math.MaxUint64-next.BurnedSupply<burned||math.MaxUint64-next.CommunityPool<community{return State{},SlashResult{},ErrArithmeticOverflow}
	next.BurnedSupply+=burned
	next.CommunityPool+=community
	next.SlashRecords[id]=SlashRecord{EvidenceID:id,ValidatorPublicKey:validator,Height:e.First.Height,Round:e.First.Round,Step:e.First.Step,TotalSlashed:totalSlashed,Burned:burned,Community:community,AppliedAtHeight:height}
	if err:=next.Validate();err!=nil{return State{},SlashResult{},err}
	return next,SlashResult{TotalSlashed:totalSlashed,Burned:burned,Community:community},nil
}
