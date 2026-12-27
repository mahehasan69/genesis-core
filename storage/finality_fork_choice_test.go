package storage

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

func forkValidatorFixture(t *testing.T) (*consensus.ValidatorSet, []ed25519.PrivateKey) {
	t.Helper()
	validators := make([]consensus.Validator, 4)
	keys := make([]ed25519.PrivateKey, 4)
	for i := range validators {
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		validators[i] = consensus.Validator{PublicKey: publicKey, Power: 1}
		keys[i] = privateKey
	}
	set, err := consensus.NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	return set, keys
}

func certifiedForkFixture(t *testing.T, blocks []core.Block, chainID string, set *consensus.ValidatorSet, keys []ed25519.PrivateKey) FinalizedHistory {
	t.Helper()
	history := FinalizedHistory{
		Blocks: blocks,
		Certificates: make(map[uint64]consensus.CommitCertificate),
		ValidatorSets: make(map[uint64]*consensus.ValidatorSet),
		ValidateBlock: func(parent, block core.Block) error {
			if block.PreviousHash != parent.Hash || block.Height != parent.Height+1 { return ErrBrokenChain }
			for _, tx := range block.Transactions { if err := tx.Verify(); err != nil { return err } }
			return nil
		},
	}
	for _, block := range blocks[1:] {
		var votes []consensus.Vote
		for i := 0; i < 3; i++ {
			vote := consensus.Vote{ChainID: chainID, Height: block.Height, Round: 0, Step: consensus.Precommit, BlockHash: block.Hash}
			if err := consensus.SignVote(&vote, keys[i]); err != nil { t.Fatal(err) }
			votes = append(votes, vote)
		}
		certificate, err := consensus.BuildCommitCertificate(votes, set, chainID, block.Height, 0, block.Hash)
		if err != nil { t.Fatal(err) }
		history.Certificates[block.Height] = certificate
		history.ValidatorSets[block.Height] = set
	}
	return history
}

func forkBlock(height uint64, parent string, timestamp int64) core.Block {
	block := core.Block{Height: height, PreviousHash: parent, Timestamp: timestamp}
	block.Hash = block.CalculateHash()
	return block
}

func TestSelectFinalizedForkChoosesHigherCertifiedPrefixNotLongerTip(t *testing.T) {
	genesis := core.NewBlock(0, "", nil)
	common := forkBlock(1, genesis.Hash, genesis.Timestamp+1)
	localTip := forkBlock(2, common.Hash, common.Timestamp+1)
	remoteTip := forkBlock(2, common.Hash, common.Timestamp+2)
	set, keys := forkValidatorFixture(t)
	local := certifiedForkFixture(t, []core.Block{genesis, common, localTip}, "fork-choice-chain", set, keys)
	remote := certifiedForkFixture(t, []core.Block{genesis, common, remoteTip}, "fork-choice-chain", set, keys)
	delete(local.Certificates, 2)
	delete(local.ValidatorSets, 2)
	decision, err := SelectFinalizedFork("fork-choice-chain", local, remote)
	if err != nil { t.Fatal(err) }
	if decision.SelectedSource != "remote" || decision.FinalizedHeight != 2 || decision.FinalizedHash != remoteTip.Hash {
		t.Fatalf("higher certified branch was not selected: %+v", decision)
	}
}

func TestSelectFinalizedForkRejectsConflictingFinalizedCertificates(t *testing.T) {
	genesis := core.NewBlock(0, "", nil)
	common := forkBlock(1, genesis.Hash, genesis.Timestamp+1)
	localTip := forkBlock(2, common.Hash, common.Timestamp+1)
	remoteTip := forkBlock(2, common.Hash, common.Timestamp+2)
	set, keys := forkValidatorFixture(t)
	local := certifiedForkFixture(t, []core.Block{genesis, common, localTip}, "fork-conflict-chain", set, keys)
	remote := certifiedForkFixture(t, []core.Block{genesis, common, remoteTip}, "fork-conflict-chain", set, keys)
	if _, err := SelectFinalizedFork("fork-conflict-chain", local, remote); !errors.Is(err, ErrConflictingFinality) {
		t.Fatalf("conflicting finalized histories were not rejected: %v", err)
	}
}

func TestSelectFinalizedForkNeverUsesUncertifiedHeight(t *testing.T) {
	genesis := core.NewBlock(0, "", nil)
	common := forkBlock(1, genesis.Hash, genesis.Timestamp+1)
	localTip := forkBlock(2, common.Hash, common.Timestamp+1)
	remoteTip := forkBlock(2, common.Hash, common.Timestamp+2)
	set, keys := forkValidatorFixture(t)
	local := certifiedForkFixture(t, []core.Block{genesis, common, localTip}, "fork-unfinalized-chain", set, keys)
	remote := certifiedForkFixture(t, []core.Block{genesis, common, remoteTip}, "fork-unfinalized-chain", set, keys)
	for height := range remote.Certificates { if height > 1 { delete(remote.Certificates, height); delete(remote.ValidatorSets, height) } }
	for height := range local.Certificates { if height > 1 { delete(local.Certificates, height); delete(local.ValidatorSets, height) } }
	decision, err := SelectFinalizedFork("fork-unfinalized-chain", local, remote)
	if err != nil { t.Fatal(err) }
	if decision.SelectedSource != "local" || decision.FinalizedHeight != 1 || decision.FinalizedHash != common.Hash {
		t.Fatalf("uncertified suffix influenced fork choice: %+v", decision)
	}
}

func TestSelectFinalizedForkRejectsMissingValidatorSet(t *testing.T) {
	genesis := core.NewBlock(0, "", nil)
	block := forkBlock(1, genesis.Hash, genesis.Timestamp+1)
	set, keys := forkValidatorFixture(t)
	history := certifiedForkFixture(t, []core.Block{genesis, block}, "fork-missing-set", set, keys)
	delete(history.ValidatorSets, 1)
	if _, err := SelectFinalizedFork("fork-missing-set", history, history); !errors.Is(err, ErrInvalidFinalityHistory) {
		t.Fatalf("missing validator set was not rejected: %v", err)
	}
}
