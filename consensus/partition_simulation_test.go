package consensus

import (
	"crypto/ed25519"
	"testing"
)

// This deterministic partition simulation gives one Byzantine proposer the
// ability to equivocate, then isolates honest validators into two groups of
// two. Neither partition has the strict >2/3 voting power needed to lock or
// commit either branch.
func TestNetworkPartitionCannotFinalizeConflictingBlocks(t *testing.T) {
	validators := make([]Validator, 4)
	keys := make([]ed25519.PrivateKey, 4)
	for i := range validators {
		validators[i], keys[i] = testValidator(t, 1)
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	proposer := set.Proposer(7, 0)
	proposerIndex := -1
	honest := make([]int, 0, 3)
	for i, key := range keys {
		if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) {
			proposerIndex = i
		} else {
			honest = append(honest, i)
		}
	}
	if proposerIndex < 0 { t.Fatal("selected proposer key not found") }

	engineA, err := NewRoundEngine("genesis-dev", 7, set)
	if err != nil { t.Fatal(err) }
	engineB, err := NewRoundEngine("genesis-dev", 7, set)
	if err != nil { t.Fatal(err) }

	proposalA := Proposal{ChainID:"genesis-dev", Height:7, Round:0, BlockHash:"partition-A", ValidRound:-1}
	proposalB := Proposal{ChainID:"genesis-dev", Height:7, Round:0, BlockHash:"partition-B", ValidRound:-1}
	if err := SignProposal(&proposalA, keys[proposerIndex]); err != nil { t.Fatal(err) }
	if err := SignProposal(&proposalB, keys[proposerIndex]); err != nil { t.Fatal(err) }
	if err := engineA.AcceptProposal(proposalA, func(string) error { return nil }); err != nil { t.Fatal(err) }
	if err := engineB.AcceptProposal(proposalB, func(string) error { return nil }); err != nil { t.Fatal(err) }

	partitionA := []int{proposerIndex, honest[0]}
	partitionB := []int{proposerIndex, honest[1]}
	for _, index := range partitionA {
		action, err := engineA.AddVote(makeVote(t, keys[index], 0, Prevote, "partition-A"))
		if err != nil { t.Fatal(err) }
		if action.Kind == ActionCommit { t.Fatal("partition A committed without quorum") }
	}
	for _, index := range partitionB {
		action, err := engineB.AddVote(makeVote(t, keys[index], 0, Prevote, "partition-B"))
		if err != nil { t.Fatal(err) }
		if action.Kind == ActionCommit { t.Fatal("partition B committed without quorum") }
	}
	if engineA.CommittedBlock() != "" || engineB.CommittedBlock() != "" {
		t.Fatalf("partition finalized conflicting blocks: A=%q B=%q", engineA.CommittedBlock(), engineB.CommittedBlock())
	}
	if hash, _ := engineA.LockedBlock(); hash != "" { t.Fatalf("partition A formed an unsafe lock: %q", hash) }
	if hash, _ := engineB.LockedBlock(); hash != "" { t.Fatalf("partition B formed an unsafe lock: %q", hash) }
}
