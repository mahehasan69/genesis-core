package economics

import (
	"encoding/hex"
	"testing"
)

func TestBondUnbondWithdrawStateTransitions(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	state:=NewState()
	bonded,changes,err:=state.Bond("owner-a",pub,100);if err!=nil{t.Fatal(err)}
	if changes.Debits["owner-a"]!=100{t.Fatal("bond debit missing")}
	if total,err:=bonded.TotalBonded();err!=nil||total!=100{t.Fatalf("active stake %d, %v",total,err)}
	unbonded,err:=bonded.Unbond("owner-a",pub,40,10,5);if err!=nil{t.Fatal(err)}
	if total,_:=unbonded.TotalBonded();total!=60{t.Fatalf("active stake after unbond=%d",total)}
	if total,_:=unbonded.TotalUnbonding();total!=40{t.Fatalf("unbonding stake=%d",total)}
	if _,_,err:=unbonded.Withdraw("owner-a",pub,14);err==nil{t.Fatal("early unbond withdrawal accepted")}
	withdrawn,credits,err:=unbonded.Withdraw("owner-a",pub,15);if err!=nil{t.Fatal(err)}
	if credits.Credits["owner-a"]!=40{t.Fatal("withdrawal credit missing")}
	if total,_:=withdrawn.TotalUnbonding();total!=0{t.Fatal("withdrawal did not clear matured entry")}
}

func TestSlashValidatorReducesActiveAndUnbondingStake(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	state:=NewState()
	state,_,err:=state.Bond("owner-a",pub,80);if err!=nil{t.Fatal(err)}
	state,err=state.Unbond("owner-a",pub,20,10,5);if err!=nil{t.Fatal(err)}
	next,result,err:=state.SlashValidator(pub,100_000,500_000);if err!=nil{t.Fatal(err)}
	if result.TotalSlashed!=8||result.Burned!=4||result.Community!=4{t.Fatalf("unexpected slash: %+v",result)}
	if active,_:=next.TotalBonded();active!=54{t.Fatalf("active stake after slash=%d",active)}
	if unbonding,_:=next.TotalUnbonding();unbonding!=18{t.Fatalf("unbonding stake after slash=%d",unbonding)}
	if next.BurnedSupply!=4||next.CommunityPool!=4{t.Fatal("slash accounting not recorded")}
}

func TestRewardDistributionCreditsDelegatorsAndValidator(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	owner:=hex.EncodeToString(pub)
	state:=NewState()
	state,_,err:=state.Bond(owner,pub,60);if err!=nil{t.Fatal(err)}
	state,_,err=state.Bond("delegator-b",pub,40);if err!=nil{t.Fatal(err)}
	policy:=NoIssuancePolicy();policy.BlockReward=101;policy.MaxSupply=2000;policy.CommunityTaxPPM=100_000;policy.MaxCommissionPPM=100_000
	state,err=state.SetValidatorCommission(owner,pub,100_000,policy);if err!=nil{t.Fatal(err)}
	next,changes,distribution,err:=state.DistributeBlockReward(policy,1000,[]RewardShare{{PublicKey:pub,Power:100,CommissionPPM:100_000}});if err!=nil{t.Fatal(err)}
	if distribution.TotalMinted!=101||next.MintedSupply!=101{t.Fatal("block reward not counted as issuance")}
	if changes.Credits[owner]!=58||changes.Credits["delegator-b"]!=32{t.Fatalf("wrong reward credits: %+v",changes.Credits)}
	if next.CommunityPool!=11{t.Fatalf("community pool=%d, want 11",next.CommunityPool)}
}

func TestRewardDistributionEnforcesMaximumSupply(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	state:=NewState()
	policy:=NoIssuancePolicy();policy.BlockReward=100;policy.MaxSupply=1050
	if _,_,_,err:=state.DistributeBlockReward(policy,1000,[]RewardShare{{PublicKey:pub,Power:1}});err==nil{t.Fatal("reward above max supply accepted")}
}

func TestValidatorStakesAggregateSelfBondAndDelegations(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	owner:=hex.EncodeToString(pub)
	state:=NewState()
	state,_,err:=state.Bond(owner,pub,60);if err!=nil{t.Fatal(err)}
	state,_,err=state.Bond("delegator",pub,40);if err!=nil{t.Fatal(err)}
	commissionPolicy:=NoIssuancePolicy();commissionPolicy.MaxCommissionPPM=100_000
	state,err=state.SetValidatorCommission(owner,pub,100_000,commissionPolicy);if err!=nil{t.Fatal(err)}
	stakes,err:=state.ValidatorStakes();if err!=nil{t.Fatal(err)}
	if len(stakes)!=1||stakes[0].SelfBond!=60||stakes[0].TotalBonded!=100||stakes[0].CommissionPPM!=100_000{t.Fatalf("wrong validator stake aggregation: %+v",stakes)}
}


func TestRewardDistributionRejectsSharesNotBackedBySelectedStake(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	policy:=NoIssuancePolicy();policy.BlockReward=10;policy.MaxSupply=1010;policy.MaxCommissionPPM=100_000
	empty:=NewState()
	if _,_,_,err:=empty.DistributeBlockReward(policy,1000,[]RewardShare{{PublicKey:pub,Power:1}});err==nil{t.Fatal("reward to an unbonded validator accepted")}
	owner:=hex.EncodeToString(pub)
	state:=NewState()
	state,_,err:=state.Bond(owner,pub,100);if err!=nil{t.Fatal(err)}
	if _,_,_,err:=state.DistributeBlockReward(policy,1000,[]RewardShare{{PublicKey:pub,Power:99}});err==nil{t.Fatal("reward power differing from selected stake accepted")}
	if _,_,_,err:=state.DistributeBlockReward(policy,1000,[]RewardShare{{PublicKey:pub,Power:100,CommissionPPM:100_001}});err==nil{t.Fatal("commission above policy cap accepted")}
}


func TestStateSupplyReconcilesLiquidBondedUnbondingCommunityAndBurns(t *testing.T){
	pub:=make([]byte,32);pub[0]=31
	state:=NewState()
	state,_,err:=state.Bond("owner",pub,60);if err!=nil{t.Fatal(err)}
	state,err=state.Unbond("owner",pub,10,1,5);if err!=nil{t.Fatal(err)}
	state.CommunityPool=5
	state.BurnedSupply=5
	if err:=state.CheckSupply(100,30,100);err!=nil{t.Fatalf("valid staking supply rejected: %v",err)}
	if err:=state.CheckSupply(100,29,100);err==nil{t.Fatal("liquid balance shortfall was not detected")}
}
