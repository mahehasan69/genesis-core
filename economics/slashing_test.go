package economics

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"math"
	"testing"
)

func testDoubleSignEvidence(t *testing.T,chain string,height uint64,pub ed25519.PublicKey,private ed25519.PrivateKey)DoubleSignEvidence{
	t.Helper()
	makeVote:=func(hash string)SignedVoteEvidence{
		vote:=SignedVoteEvidence{ChainID:chain,Height:height,Round:2,Step:2,BlockHash:hash,ValidatorPublicKey:append([]byte(nil),pub...)}
		vote.Signature=ed25519.Sign(private,vote.signingBytes())
		return vote
	}
	entries:=[]ValidatorSetEntry{{PublicKey:append([]byte(nil),pub...),Power:1}}
	fingerprint,err:=CalculateValidatorSetFingerprint(entries);if err!=nil{t.Fatal(err)}
	return DoubleSignEvidence{First:makeVote("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),Second:makeVote("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"),ValidatorSet:entries,ValidatorSetFingerprint:fingerprint}
}

func slashingFixture(t *testing.T)(State,Policy,DoubleSignEvidence,string){
	t.Helper()
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	owner:=hex.EncodeToString(pub)
	state:=NewState();state.Height=10
	state.Delegations[owner]=map[string]uint64{owner:100}
	state.Delegations["delegator"]=map[string]uint64{owner:50}
	state.Unbondings=[]UnbondingEntry{{Owner:owner,ValidatorPublicKey:pub,Amount:50,CreatedHeight:5,ReleaseHeight:25}}
	policy:=NoIssuancePolicy();policy.SlashDoubleSignPPM=500000;policy.SlashBurnPPM=200000
	return state,policy,testDoubleSignEvidence(t,"genesis-test",10,pub,private),owner
}

func TestSlashDoubleSignerVerifiesAndAccountsAllStake(t *testing.T){
	state,policy,evidence,owner:=slashingFixture(t)
	before,err:=state.Root();if err!=nil{t.Fatal(err)}
	advanced,err:=state.AdvanceHeight(11);if err!=nil{t.Fatal(err)}
	next,result,err:=advanced.SlashDoubleSigner(evidence,policy,"genesis-test",11);if err!=nil{t.Fatal(err)}
	if result.TotalSlashed!=100||result.Burned!=20||result.Community!=80{t.Fatalf("unexpected slash result: %+v",result)}
	if next.Delegations[owner][owner]!=25||next.Delegations["delegator"][owner]!=25||len(next.Unbondings)!=1||next.Unbondings[0].Amount!=50{t.Fatalf("unexpected remaining stake: %+v %+v",next.Delegations,next.Unbondings)}
	if next.BurnedSupply!=20||next.CommunityPool!=80||len(next.SlashRecords)!=1{t.Fatalf("slash accounting not committed: %+v",next)}
	if len(next.JailedValidators)!=0{t.Fatalf("default policy unexpectedly jailed validator: %+v",next.JailedValidators)}
	after,err:=next.Root();if err!=nil{t.Fatal(err)};if before==after{t.Fatal("slash did not change economic root")}
	if _,_,err=next.SlashDoubleSigner(evidence,policy,"genesis-test",11);err!=ErrEvidenceAlreadyProcessed{t.Fatalf("duplicate evidence error = %v",err)}
}

func TestDoubleSignEvidenceRejectsTamperingAndWrongContext(t *testing.T){
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	evidence:=testDoubleSignEvidence(t,"genesis-test",10,pub,private)
	if err:=VerifyDoubleSignEvidence(evidence,"genesis-test",11);err!=nil{t.Fatal(err)}
	tampered:=evidence;tampered.Second.BlockHash="cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if err:=VerifyDoubleSignEvidence(tampered,"genesis-test",11);err==nil{t.Fatal("tampered signed vote accepted")}
	if err:=VerifyDoubleSignEvidence(evidence,"wrong-chain",11);err==nil{t.Fatal("wrong chain accepted")}
	if err:=VerifyDoubleSignEvidence(evidence,"genesis-test",10);err==nil{t.Fatal("same-height evidence accepted")}
}

func TestDurableStoreAppliesSlashingOnceAcrossRestart(t *testing.T){
	state,policy,evidence,_:=slashingFixture(t)
	store,err:=OpenStoreWithPolicy(t.TempDir()+"/economic.json",policy);if err!=nil{t.Fatal(err)}
	if err=store.Apply(func(_ State,governance GovernanceState)(State,GovernanceState,error){state.Governance=governance;return state,governance,nil});err!=nil{t.Fatal(err)}
	result,err:=store.ApplyDoubleSignEvidence(evidence,"genesis-test",11);if err!=nil{t.Fatal(err)}
	if result.TotalSlashed!=100{t.Fatalf("unexpected result: %+v",result)}
	path:=store.path
	reopened,err:=OpenStoreWithPolicy(path,policy);if err!=nil{t.Fatal(err)}
	staking,_,err:=reopened.Snapshot();if err!=nil{t.Fatal(err)}
	if len(staking.SlashRecords)!=1||staking.BurnedSupply!=20||staking.CommunityPool!=80{t.Fatalf("slashing not recovered: %+v",staking)}
	if _,err=reopened.ApplyDoubleSignEvidence(evidence,"genesis-test",12);err!=ErrEvidenceAlreadyProcessed{t.Fatalf("replayed evidence error = %v",err)}
}

func TestDoubleSignEvidenceRejectsSignerOutsideCommittedValidatorSet(t *testing.T){
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	otherPub,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	evidence:=testDoubleSignEvidence(t,"genesis-test",10,pub,private)
	evidence.ValidatorSet=[]ValidatorSetEntry{{PublicKey:otherPub,Power:1}}
	evidence.ValidatorSetFingerprint,err=CalculateValidatorSetFingerprint(evidence.ValidatorSet);if err!=nil{t.Fatal(err)}
	if err=VerifyDoubleSignEvidence(evidence,"genesis-test",11);err!=ErrInvalidDoubleSignEvidence{t.Fatalf("non-member signer evidence error = %v",err)}
}

func TestValidatorSetEvidenceFingerprintRejectsMalformedSnapshots(t *testing.T){
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	evidence:=testDoubleSignEvidence(t,"genesis-test",10,pub,private)
	wrongFingerprint:=evidence
	wrongFingerprint.ValidatorSetFingerprint=hex.EncodeToString(make([]byte,32))
	if err:=VerifyDoubleSignEvidence(wrongFingerprint,"genesis-test",11);err==nil{t.Fatal("tampered validator-set fingerprint accepted")}
	duplicate:=[]ValidatorSetEntry{{PublicKey:pub,Power:1},{PublicKey:pub,Power:2}}
	if _,err:=CalculateValidatorSetFingerprint(duplicate);err==nil{t.Fatal("duplicate validator key accepted")}
	overflow:=[]ValidatorSetEntry{{PublicKey:pub,Power:math.MaxUint64}}
	otherPub,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	overflow=append(overflow,ValidatorSetEntry{PublicKey:otherPub,Power:1})
	if _,err:=CalculateValidatorSetFingerprint(overflow);err!=ErrArithmeticOverflow{t.Fatalf("validator power overflow error = %v",err)}
	if _,err:=CalculateValidatorSetFingerprint([]ValidatorSetEntry{{PublicKey:pub,Power:0}});err==nil{t.Fatal("zero-power validator accepted")}
}
