package economics

import (
	"encoding/hex"
	"path/filepath"
	"testing"
)

func TestEconomicStoreGovernanceLifecyclePersistsEveryStage(t *testing.T) {
	policy := NoIssuancePolicy()
	policy.GovernanceDeposit = 10
	policy.GovernanceVotingBlocks = 2
	policy.GovernanceQuorumPPM = 500_000
	policy.GovernancePassPPM = 600_000
	policy.GovernanceTimelockBlocks = 2
	path := filepath.Join(t.TempDir(), "governance.json")
	store, err := OpenStoreWithPolicy(path, policy)
	if err != nil { t.Fatal(err) }

	a, b := make([]byte, 32), make([]byte, 32)
	a[0], b[0] = 1, 2
	alice, bob := hex.EncodeToString(a), hex.EncodeToString(b)
	err = store.Apply(func(staking State, governance GovernanceState) (State, GovernanceState, error) {
		next, _, err := staking.Bond(alice, a, 60)
		if err != nil { return State{}, GovernanceState{}, err }
		next, _, err = next.Bond(bob, b, 40)
		return next, governance, err
	})
	if err != nil { t.Fatal(err) }

	id, deposit, err := store.SubmitProposal(10, alice, []byte("parameter=42"), 10)
	if err != nil || deposit.Debits[alice] != 10 { t.Fatalf("submit: %v %+v", err, deposit) }
	reopened, err := OpenStoreWithPolicy(path, policy)
	if err != nil { t.Fatal(err) }
	if err = reopened.CastGovernanceVote(id, alice, VoteYes, 11); err != nil { t.Fatal(err) }
	if err = reopened.CastGovernanceVote(id, bob, VoteYes, 12); err != nil { t.Fatal(err) }
	if _, _, err = reopened.FinalizeGovernanceProposal(id, 12); err == nil { t.Fatal("proposal finalized before voting window closed") }
	tally, refund, err := reopened.FinalizeGovernanceProposal(id, 13)
	if err != nil || !tally.Passed || tally.Yes != 100 || len(refund.Credits) != 0 { t.Fatalf("finalize: %v %+v %+v", err, tally, refund) }
	reopened, err = OpenStoreWithPolicy(path, policy)
	if err != nil { t.Fatal(err) }
	if _, _, err = reopened.ActivateGovernanceProposal(id, 13); err == nil { t.Fatal("proposal activated before timelock") }
	payload, credit, err := reopened.ActivateGovernanceProposal(id, 14)
	if err != nil || string(payload) != "parameter=42" || credit.Credits[alice] != 10 { t.Fatalf("activate: %v %q %+v", err, payload, credit) }
	state, governance, err := reopened.Snapshot()
	if err != nil { t.Fatal(err) }
	if err = state.ValidateWithPolicy(policy); err != nil { t.Fatal(err) }
	if err = governance.ValidateWithPolicy(policy); err != nil { t.Fatal(err) }
	if governance.Proposals[id].Status != ProposalActivated { t.Fatal("activated status not durable") }
}

func TestEconomicStoreRejectedGovernanceActionDoesNotChangeState(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "governance.json"))
	if err != nil { t.Fatal(err) }
	if err = store.CastGovernanceVote("missing", "alice", VoteYes, 1); err == nil { t.Fatal("vote for missing proposal accepted") }
	_, governance, err := store.Snapshot()
	if err != nil { t.Fatal(err) }
	if len(governance.Proposals) != 0 || len(governance.Votes) != 0 { t.Fatal("rejected vote mutated governance state") }
}
