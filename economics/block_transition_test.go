package economics

import (
	"crypto/ed25519"
	"testing"
)

func TestApplyStakingBlockAggregatesAndCommitsOperationsAtomically(t *testing.T){
	validator:=make(ed25519.PublicKey,ed25519.PublicKeySize);validator[0]=11
	policy:=NoIssuancePolicy()
	state:=NewState()
	next,changes,err:=ApplyStakingBlock(state,policy,1,[]StakingOperation{
		{Owner:"alice",ValidatorPublicKey:validator,Action:StakingBond,Amount:40},
		{Owner:"alice",ValidatorPublicKey:validator,Action:StakingBond,Amount:60},
	});if err!=nil{t.Fatal(err)}
	if changes.Debits["alice"]!=100{t.Fatalf("aggregated debit=%d",changes.Debits["alice"])}
	if total,_:=next.TotalBonded();total!=100{t.Fatalf("bonded stake=%d",total)}
	if next.Height!=1{t.Fatalf("economic height=%d",next.Height)}
	before,_:=next.Root()
	if _,_,err:=ApplyStakingBlock(next,policy,2,[]StakingOperation{
		{Owner:"alice",ValidatorPublicKey:validator,Action:StakingUnbond,Amount:20},
		{Owner:"alice",ValidatorPublicKey:validator,Action:StakingWithdraw,Amount:1},
	});err==nil{t.Fatal("invalid operation batch accepted")}
	after,_:=next.Root()
	if before!=after{t.Fatal("rejected staking block mutated original state")}
}

func TestApplyEmptyStakingBlockStillAdvancesEconomicHeight(t *testing.T){
	state:=NewState()
	next,changes,err:=ApplyStakingBlock(state,NoIssuancePolicy(),1,nil);if err!=nil{t.Fatal(err)}
	if next.Height!=1||len(changes.Debits)!=0||len(changes.Credits)!=0{t.Fatal("empty block did not produce deterministic no-op transition")}
}
