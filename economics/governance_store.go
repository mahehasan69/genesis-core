package economics

// SubmitProposal durably records a governance proposal and returns the
// deposit debit that the canonical account ledger must apply atomically.
func (s *Store) SubmitProposal(height uint64, proposer string, payload []byte, deposit uint64) (string, BalanceChanges, error) {
	var id string
	var changes BalanceChanges
	err := s.Apply(func(staking State, governance GovernanceState) (State, GovernanceState, error) {
		next, proposalID, delta, err := governance.SubmitProposal(staking, s.policy, height, proposer, payload, deposit)
		if err != nil { return State{}, GovernanceState{}, err }
		id, changes = proposalID, delta
		return staking, next, nil
	})
	if err != nil { return "", BalanceChanges{}, err }
	return id, changes, nil
}

// CastGovernanceVote durably records one snapshot-weighted vote.
func (s *Store) CastGovernanceVote(proposalID, voter string, option VoteOption, height uint64) error {
	return s.Apply(func(staking State, governance GovernanceState) (State, GovernanceState, error) {
		next, err := governance.CastVote(proposalID, voter, option, height)
		return staking, next, err
	})
}

// FinalizeGovernanceProposal durably finalizes a proposal and returns the
// deposit refund when the proposal fails.
func (s *Store) FinalizeGovernanceProposal(proposalID string, height uint64) (GovernanceTally, BalanceChanges, error) {
	var tally GovernanceTally
	var changes BalanceChanges
	err := s.Apply(func(staking State, governance GovernanceState) (State, GovernanceState, error) {
		next, result, delta, err := governance.FinalizeProposal(s.policy, proposalID, height)
		if err != nil { return State{}, GovernanceState{}, err }
		tally, changes = result, delta
		return staking, next, nil
	})
	if err != nil { return GovernanceTally{}, BalanceChanges{}, err }
	return tally, changes, nil
}

// ActivateGovernanceProposal durably marks a passed proposal activated and
// returns its payload and deposit credit for canonical application.
func (s *Store) ActivateGovernanceProposal(proposalID string, height uint64) ([]byte, BalanceChanges, error) {
	var payload []byte
	var changes BalanceChanges
	err := s.Apply(func(staking State, governance GovernanceState) (State, GovernanceState, error) {
		next, activatedPayload, delta, err := governance.ActivateProposal(proposalID, height)
		if err != nil { return State{}, GovernanceState{}, err }
		payload, changes = append([]byte(nil), activatedPayload...), delta
		return staking, next, nil
	})
	if err != nil { return nil, BalanceChanges{}, err }
	return payload, changes, nil
}
