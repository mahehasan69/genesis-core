package economics

import (
	"crypto/ed25519"
	"encoding/hex"
	"testing"
)

func TestApplyStakingActionsEnforcesUnbondingAndPartialWithdrawals(t *testing.T){
	validator:=make(ed25519.PublicKey,ed25519.PublicKeySize);validator[0]=7
	policy:=NoIssuancePolicy();policy.UnbondingBlocks=5
	state:=NewState()
	var changes BalanceChanges
	var err error
	state,changes,err=ApplyStakingAction(state,policy,"owner",validator,StakingBond,100,1);if err!=nil{t.Fatal(err)}
	if changes.Debits["owner"]!=100{t.Fatal("bond did not debit liquid balance")}
	state,err=state.AdvanceHeight(1);if err!=nil{t.Fatal(err)}
	state,changes,err=ApplyStakingAction(state,policy,"owner",validator,StakingUnbond,60,2);if err!=nil{t.Fatal(err)}
	if len(changes.Credits)!=0{t.Fatal("unbonding incorrectly released liquid funds")}
	state,err=state.AdvanceHeight(2);if err!=nil{t.Fatal(err)}
	if _,_,err=ApplyStakingAction(state,policy,"owner",validator,StakingWithdraw,20,3);err==nil{t.Fatal("withdrawal before release height accepted")}
	for height:=uint64(3);height<=6;height++{state,err=state.AdvanceHeight(height);if err!=nil{t.Fatal(err)}}
	state,changes,err=ApplyStakingAction(state,policy,"owner",validator,StakingWithdraw,20,7);if err!=nil{t.Fatal(err)}
	if changes.Credits["owner"]!=20{t.Fatal("partial withdrawal amount incorrect")}
	if unbonding,_:=state.TotalUnbonding();unbonding!=40{t.Fatalf("remaining unbonding=%d",unbonding)}
	if active,_:=state.TotalBonded();active!=40{t.Fatalf("active stake=%d",active)}
	state,changes,err=ApplyStakingAction(state,policy,"owner",validator,StakingWithdraw,40,7);if err!=nil{t.Fatal(err)}
	if changes.Credits["owner"]!=40{t.Fatal("final withdrawal credit incorrect")}
	if unbonding,_:=state.TotalUnbonding();unbonding!=0{t.Fatal("matured stake not fully withdrawn")}
}

func TestWithdrawAmountIsAtomicWhenMaturedAmountIsInsufficient(t *testing.T){
	validator:=make(ed25519.PublicKey,ed25519.PublicKeySize);validator[0]=8
	state:=NewState()
	state,_,err:=state.Bond("owner",validator,50);if err!=nil{t.Fatal(err)}
	state,err=state.Unbond("owner",validator,20,3,2);if err!=nil{t.Fatal(err)}
	before,_:=state.Root()
	if _,_,err=state.WithdrawAmount("owner",validator,21,5);err==nil{t.Fatal("withdrawal above matured amount accepted")}
	after,_:=state.Root()
	if before!=after{t.Fatal("failed withdrawal mutated staking state")}
}

func TestApplyStakingActionRejectsUnknownActionAndInvalidPolicy(t *testing.T){
	validator:=make(ed25519.PublicKey,ed25519.PublicKeySize)
	state:=NewState()
	if _,_,err:=ApplyStakingAction(state,NoIssuancePolicy(),"owner",validator,StakingAction(99),1,1);err==nil{t.Fatal("unknown staking action accepted")}
	policy:=NoIssuancePolicy();policy.UnbondingBlocks=0
	if _,_,err:=ApplyStakingAction(state,policy,"owner",validator,StakingBond,1,1);err==nil{t.Fatal("invalid staking policy accepted")}
}


func TestEconomicStateHeightAdvancesExactlyOneBlock(t *testing.T){
	state:=NewState()
	next,err:=state.AdvanceHeight(1);if err!=nil{t.Fatal(err)}
	if next.Height!=1{t.Fatalf("height=%d",next.Height)}
	if _,err=next.AdvanceHeight(3);err==nil{t.Fatal("skipped economic height accepted")}
	if _,err=next.AdvanceHeight(1);err==nil{t.Fatal("repeated economic height accepted")}
	if _,err=state.AdvanceHeight(0);err==nil{t.Fatal("genesis height re-advance accepted")}
}


func TestValidatorCommissionRequiresSelfBondAndPolicyAuthorization(t *testing.T){
	pub:=make(ed25519.PublicKey,ed25519.PublicKeySize);pub[0]=44
	owner:=hex.EncodeToString(pub)
	policy:=NoIssuancePolicy();policy.MaxCommissionPPM=100_000
	state:=NewState()
	state,_,err:=state.Bond("delegator",pub,100);if err!=nil{t.Fatal(err)}
	if _,err=state.SetValidatorCommission(owner,pub,50_000,policy);err==nil{t.Fatal("commission set without validator self-bond accepted")}
	state,_,err=state.Bond(owner,pub,10);if err!=nil{t.Fatal(err)}
	if _,err=state.SetValidatorCommission("delegator",pub,50_000,policy);err==nil{t.Fatal("delegator changed validator commission")}
	if _,err=state.SetValidatorCommission(owner,pub,100_001,policy);err==nil{t.Fatal("commission above policy cap accepted")}
	next,err:=state.SetValidatorCommission(owner,pub,50_000,policy);if err!=nil{t.Fatal(err)}
	if next.Commissions[owner]!=50_000{t.Fatal("commission update was not stored")}
	next,err=next.SetValidatorCommission(owner,pub,0,policy);if err!=nil{t.Fatal(err)}
	if _,ok:=next.Commissions[owner];ok{t.Fatal("zero commission was not canonicalized to absence")}
}
