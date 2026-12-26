package economics

import "sort"

type GovernanceAction uint8

const (
	GovernanceSubmitProposal GovernanceAction = iota + 1
	GovernanceCastVote
)

type GovernanceOperation struct {
	Owner string
	Action GovernanceAction
	ProposalID string
	Payload []byte
	Deposit uint64
	Option VoteOption
}

// ApplyGovernanceBlock applies signed governance operations and deterministic
// proposal lifecycle transitions to the governance state embedded in State.
// Voting power is snapshotted from post-staking state for proposal creation.
func ApplyGovernanceBlock(state State, policy Policy, height uint64, operations []GovernanceOperation) (State, BalanceChanges, error) {
	if height==0 || state.Height != height { return State{}, BalanceChanges{}, ErrInvalidGovernanceTally }
	next := state.clone()
	changes := BalanceChanges{Debits: map[string]uint64{}, Credits: map[string]uint64{}}
	for _, operation := range operations {
		var delta BalanceChanges
		switch operation.Action {
		case GovernanceSubmitProposal:
			governance, _, balanceChanges, err := next.Governance.SubmitProposal(next, policy, height-1, operation.Owner, operation.Payload, operation.Deposit)
			if err != nil { return State{}, BalanceChanges{}, err }
			next.Governance = governance
			delta = balanceChanges
		case GovernanceCastVote:
			governance, err := next.Governance.CastVote(operation.ProposalID, operation.Owner, operation.Option, height)
			if err != nil { return State{}, BalanceChanges{}, err }
			next.Governance = governance
		default:
			return State{}, BalanceChanges{}, ErrInvalidGovernanceTally
		}
		if err := mergeBalanceChanges(&changes, delta); err != nil { return State{}, BalanceChanges{}, err }
	}
	ids := make([]string, 0, len(next.Governance.Proposals))
	for id := range next.Governance.Proposals { ids = append(ids, id) }
	sort.Strings(ids)
	for _, id := range ids {
		proposal := next.Governance.Proposals[id]
		if proposal.Status == ProposalVoting && height > proposal.Window.EndHeight {
			governance, _, delta, err := next.Governance.FinalizeProposal(policy, id, height)
			if err != nil { return State{}, BalanceChanges{}, err }
			next.Governance = governance
			if err := mergeBalanceChanges(&changes, delta); err != nil { return State{}, BalanceChanges{}, err }
			proposal = next.Governance.Proposals[id]
		}
		if proposal.Status == ProposalPassed && height >= proposal.Window.ActivationHeight {
			governance, _, delta, err := next.Governance.ActivateProposal(id, height)
			if err != nil { return State{}, BalanceChanges{}, err }
			next.Governance = governance
			if err := mergeBalanceChanges(&changes, delta); err != nil { return State{}, BalanceChanges{}, err }
		}
	}
	if err := next.Governance.ValidateWithPolicy(policy); err != nil { return State{}, BalanceChanges{}, err }
	return next, changes, nil
}
