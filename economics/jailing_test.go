package economics

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
)

func prepareJailedValidator(t *testing.T)(State,Policy,DoubleSignEvidence,ed25519.PublicKey,string){
	t.Helper()
	state,policy,evidence,owner:=slashingFixture(t)
	pub,err:=hex.DecodeString(owner);if err!=nil{t.Fatal(err)}
	policy.DoubleSignJailBlocks=3
	advanced,err:=state.AdvanceHeight(11);if err!=nil{t.Fatal(err)}
	jailed,_,err:=advanced.SlashDoubleSigner(evidence,policy,"genesis-test",11);if err!=nil{t.Fatal(err)}
	return jailed,policy,evidence,ed25519.PublicKey(pub),owner
}

func TestDoubleSignJailExcludesValidatorUntilSelfUnjailed(t *testing.T){
	state,policy,_,pub,owner:=prepareJailedValidator(t)
	record,ok:=state.JailedValidators[owner];if !ok||record.JailedUntilHeight!=14||record.UnjailedAtHeight!=0{t.Fatalf("unexpected jail record: %+v",record)}
	stakes,err:=state.ValidatorStakes();if err!=nil{t.Fatal(err)};if len(stakes)!=0{t.Fatalf("jailed validator remained eligible: %+v",stakes)}
	if _,err=state.UnjailValidator(owner,pub,12,policy);!errors.Is(err,ErrJailPeriodActive){t.Fatalf("early unjail error = %v",err)}
	if _,err=state.UnjailValidator("delegator",pub,12,policy);!errors.Is(err,ErrInvalidStake){t.Fatalf("delegator unjail error = %v",err)}
	for state.Height<13{state,err=state.AdvanceHeight(state.Height+1);if err!=nil{t.Fatal(err)}}
	operations:=[]StakingOperation{{Owner:owner,ValidatorPublicKey:pub,Action:StakingUnjail}}
	unjailed,_,err:=ApplyStakingBlock(state,policy,14,operations)
	if err!=nil{t.Fatal(err)}
	record=unj jailed.JailedValidators[owner]
	if record.UnjailedAtHeight!=14{t.Fatalf("unjail height not committed: %+v",record)}
	stakes,err=unj jailed.ValidatorStakes();if err!=nil{t.Fatal(err)}
	if len(stakes)!=1||string(stakes[0].PublicKey)!=string(pub){t.Fatalf("validator did not regain eligibility: %+v",stakes)}
}

func TestUnjailRequiresRestoredMinimumSelfBond(t *testing.T){
	state,policy,_,pub,owner:=prepareJailedValidator(t)
	policy.MinSelfBond=50
	for state.Height<13{next,err:=state.AdvanceHeight(state.Height+1);if err!=nil{t.Fatal(err)};state=next}
	operations:=[]StakingOperation{{Owner:owner,ValidatorPublicKey:pub,Action:StakingUnjail}}
	if _,_,err:=ApplyStakingBlock(state,policy,14,operations);!errors.Is(err,ErrInsufficientSelfBond){t.Fatalf("underbonded unjail error = %v",err)}
	operations=[]StakingOperation{
		{Owner:owner,ValidatorPublicKey:pub,Action:StakingBond,Amount:25},
		{Owner:owner,ValidatorPublicKey:pub,Action:StakingUnjail},
	}
	next,_,err:=ApplyStakingBlock(state,policy,14,operations);if err!=nil{t.Fatal(err)}
	if next.JailedValidators[owner].UnjailedAtHeight!=14{t.Fatal("validator was not unjailed after restoring minimum self-bond")}
	stakes,err:=next.ValidatorStakes();if err!=nil{t.Fatal(err)}
	if len(stakes)!=1||stakes[0].SelfBond<policy.MinSelfBond{t.Fatalf("validator eligibility not restored: %+v",stakes)}
}

func TestDoubleSignJailDeadlineOverflowRejectsTransition(t *testing.T){
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	owner:=hex.EncodeToString(pub)
	height:=^uint64(0)-1
	state:=NewState();state.Height=height;state.Delegations[owner]=map[string]uint64{owner:100}
	policy:=NoIssuancePolicy();policy.DoubleSignJailBlocks=10
	evidence:=testDoubleSignEvidence(t,"genesis-test",height-1,pub,private)
	if _,_,err:=state.SlashDoubleSigner(evidence,policy,"genesis-test",height);!errors.Is(err,ErrArithmeticOverflow){t.Fatalf("jail deadline overflow error = %v",err)}
}
