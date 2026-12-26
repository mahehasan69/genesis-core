package economics

import (
	"encoding/hex"
	"testing"
)

func TestApplyEconomicBlockCombinesStakeAndRewardAtomically(t *testing.T){
	pub:=make([]byte,32);pub[0]=21
	owner:=hex.EncodeToString(pub)
	state:=NewState()
	state,_,err:=state.Bond(owner,pub,100);if err!=nil{t.Fatal(err)}
	policy:=NoIssuancePolicy()
	policy.BlockReward=100
	policy.MaxSupply=1100
	policy.MaxCommissionPPM=100_000
	state,err=state.SetValidatorCommission(owner,pub,100_000,policy);if err!=nil{t.Fatal(err)}
	next,changes,rewards,err:=ApplyEconomicBlock(state,policy,1000,1,[]StakingOperation{{Owner:"delegator",ValidatorPublicKey:pub,Action:StakingBond,Amount:50}},[]RewardShare{{PublicKey:pub,Power:150,CommissionPPM:100_000}})
	if err!=nil{t.Fatal(err)}
	if next.Height!=1||next.MintedSupply!=100{t.Fatalf("unexpected economic block state: %+v",next)}
	if changes.Debits["delegator"]!=50||changes.Credits[owner]!=70||changes.Credits["delegator"]!=30{t.Fatalf("combined balance changes incorrect: %+v",changes)}
	if rewards.TotalMinted!=100{t.Fatalf("reward amount=%d",rewards.TotalMinted)}
}

func TestApplyEconomicBlockRejectsInvalidRewardWithoutPublishingStake(t *testing.T){
	pub:=make([]byte,32);pub[0]=22
	state:=NewState()
	before,_:=state.Root()
	policy:=NoIssuancePolicy();policy.BlockReward=10;policy.MaxSupply=1010
	if _,_,_,err:=ApplyEconomicBlock(state,policy,1000,1,[]StakingOperation{{Owner:"owner",ValidatorPublicKey:pub,Action:StakingBond,Amount:10}},nil);err==nil{t.Fatal("reward block without a selected validator was accepted")}
	after,_:=state.Root()
	if before!=after{t.Fatal("rejected economic block mutated original state")}
}
