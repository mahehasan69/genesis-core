package economics

// ApplyBlock commits one staking/reward transition through the durable
// sidecar store. The caller must apply the returned liquid-balance changes
// in the same canonical block commit; this method alone is not a ledger commit.
func (s *Store) ApplyBlock(height, initialSupply uint64, operations []StakingOperation, rewardShares []RewardShare) (BalanceChanges, RewardDistribution, error) {
	var changes BalanceChanges
	var distribution RewardDistribution
	err := s.Apply(func(staking State, governance GovernanceState) (State, GovernanceState, error) {
		next, delta, rewards, err := ApplyEconomicBlock(staking, s.policy, initialSupply, height, operations, rewardShares)
		if err != nil {
			return State{}, GovernanceState{}, err
		}
		changes = delta
		distribution = rewards
		return next, governance, nil
	})
	if err != nil {
		return BalanceChanges{}, RewardDistribution{}, err
	}
	return changes, distribution, nil
}
