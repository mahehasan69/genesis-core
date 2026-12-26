package economics

import "crypto/ed25519"

// ApplyEconomicBlock composes staking operations and the configured block
// reward into one deterministic economic transition. The caller must supply
// validator shares derived from the verified canonical validator set.
func ApplyEconomicBlock(state State,policy Policy,initialSupply,height uint64,operations []StakingOperation,rewardShares []RewardShare)(State,BalanceChanges,RewardDistribution,error){
	next,changes,err:=ApplyStakingBlock(state,policy,height,operations)
	if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	_ = ed25519.PublicKey(nil) // keep the public-key transaction type explicit at this package boundary.
	rewarded,rewardChanges,distribution,err:=next.DistributeBlockReward(policy,initialSupply,rewardShares)
	if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	if err=mergeBalanceChanges(&changes,rewardChanges);err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	return rewarded,changes,distribution,nil
}
