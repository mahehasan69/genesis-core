package nodeapp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

// TestValidatorSetTransitionCommitsAcrossNetworkAndSurvivesRestart exercises
// three lifecycle guarantees together: multi-validator finality under the old
// set, activation/recovery under the replacement set, and exclusion of the
// removed validator after restart.
func TestValidatorSetTransitionCommitsAcrossNetworkAndSurvivesRestart(t *testing.T) {
	const count = 4
	const chainID = "validator-transition-network-recovery"
	keys := make([]ed25519.PrivateKey, count)
	oldValidators := make([]consensus.Validator, count)
	declarations := make([]GenesisValidatorConfig, count)
	for i := range keys {
		pub, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = private
		oldValidators[i] = consensus.Validator{PublicKey: pub, Power: 1}
		declarations[i] = GenesisValidatorConfig{PublicKey: hex.EncodeToString(pub), Power: 1}
	}
	oldSet, err := consensus.NewValidatorSet(oldValidators)
	if err != nil { t.Fatal(err) }
	replacementPub, replacementKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	nextValidators := append([]consensus.Validator(nil), oldValidators[:count-1]...)
	nextValidators = append(nextValidators, consensus.Validator{PublicKey: replacementPub, Power: 1})
	nextSet, err := consensus.NewValidatorSet(nextValidators)
	if err != nil { t.Fatal(err) }
	transition, candidateSet, err := consensus.NewValidatorSetReplacement(oldSet, 2,
		[][]byte{oldValidators[count-1].PublicKey},
		[]consensus.Validator{{PublicKey: replacementPub, Power: 1}})
	if err != nil { t.Fatal(err) }
	if candidateSet.Fingerprint() != nextSet.Fingerprint() { t.Fatal("replacement candidate fingerprint mismatch") }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runtimes := make([]*Runtime, count)
	configs := make([]Config, count)
	for i := range runtimes {
		cfg := Config{
			ChainID: chainID,
			DataDir: filepath.Join(t.TempDir(), fmt.Sprintf("validator-%d", i)),
			ListenAddress: "127.0.0.1:0", APIAddress: "127.0.0.1:0",
			PoolCapacity: 100, GenesisAllocations: map[string]uint64{},
			GenesisValidators: declarations, ValidatorEnabled: true,
		}
		configPath := filepath.Join(cfg.DataDir, "genesis.json")
		if err = Init(configPath, cfg); err != nil { t.Fatalf("init validator %d: %v", i, err) }
		cfg, err = Load(configPath)
		if err != nil { t.Fatalf("load validator %d: %v", i, err) }
		keyPath := filepath.Join(cfg.DataDir, "node.key")
		if err = os.WriteFile(keyPath, []byte(hex.EncodeToString(keys[i])), 0600); err != nil { t.Fatal(err) }
		if err = os.Chmod(keyPath, 0600); err != nil { t.Fatal(err) }
		runtimes[i], err = Open(cfg)
		if err != nil { t.Fatalf("open validator %d: %v", i, err) }
		configs[i] = cfg
		if err = runtimes[i].Start(ctx); err != nil { t.Fatalf("start validator %d: %v", i, err) }
	}
	defer func() { for _, runtime := range runtimes { _ = runtime.Close() } }()
	for i := range runtimes {
		for j := i + 1; j < count; j++ {
			if err = runtimes[i].Node.Connect(runtimes[j].Node.Addr()); err != nil {
				t.Fatalf("connect validators %d and %d: %v", i, j, err)
			}
		}
	}
	waitUntil(t, "four-validator transition test mesh", func() bool {
		for _, runtime := range runtimes { if runtime.Node.PeerCount() != count-1 { return false } }
		return true
	})

	genesis, err := runtimes[0].Ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(1, genesis.Hash, nil)
	block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
	block.NextValidatorSetFingerprint = nextSet.Fingerprint()
	block.AccountStateRoot, err = runtimes[0].Ledger.PreviewStateRoot(block)
	if err != nil { t.Fatal(err) }
	block.Hash = block.CalculateHash()
	for i, runtime := range runtimes {
		if err = runtime.Candidates.Add(chainID, block, runtime.Ledger.ValidateBlock); err != nil {
			t.Fatalf("stage transition block at validator %d: %v", i, err)
		}
	}
	proposer := oldSet.Proposer(1, 0)
	proposerIndex := -1
	for i, key := range keys {
		if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerIndex = i; break }
	}
	if proposerIndex < 0 { t.Fatal("could not identify transition-block proposer") }
	proposal, vote, err := runtimes[proposerIndex].Driver.Propose(block.Hash)
	if err != nil { t.Fatalf("propose transition block: %v", err) }
	if err = runtimes[proposerIndex].Service.BroadcastProposal(proposal); err != nil { t.Fatal(err) }
	if err = runtimes[proposerIndex].Service.BroadcastVote(vote); err != nil { t.Fatal(err) }
	waitUntil(t, "all four validators to commit the old-set-certified transition block", func() bool {
		for _, runtime := range runtimes { if runtime.Ledger.Height() != 1 { return false } }
		return true
	})

	var certificate consensus.CommitCertificate
	for i, runtime := range runtimes {
		certificate, err = runtime.Driver.CommitCertificate()
		if err != nil { t.Fatalf("validator %d commit certificate: %v", i, err) }
		if err = certificate.Verify(oldSet); err != nil { t.Fatalf("validator %d old-set certificate invalid: %v", i, err) }
		if err = runtime.ValidatorHistory.Append(consensus.ValidatorSetHistoryRecord{
			Header: block.Header(), Certificate: certificate, Transition: transition,
		}); err != nil { t.Fatalf("persist validator %d transition: %v", i, err) }
		if err = runtime.refreshNextValidatorSet(); err != nil { t.Fatalf("refresh validator %d next set: %v", i, err) }
		if runtime.NextValidatorSet.Fingerprint() != nextSet.Fingerprint() {
			t.Fatalf("validator %d did not activate replacement set for height 2", i)
		}
	}
	for i, runtime := range runtimes {
		if err = runtime.Close(); err != nil { t.Fatalf("close validator %d: %v", i, err) }
	}

	// The removed validator's old key must not be able to reopen at height 2.
	if _, err = Open(configs[count-1]); !errors.Is(err, consensus.ErrNotValidator) {
		t.Fatalf("removed validator reopened after activation: %v", err)
	}
	// Replacing the key on the same durable node recovers the exact authenticated
	// transition history and permits the newly admitted validator at height 2.
	keyPath := filepath.Join(configs[count-1].DataDir, "node.key")
	if err = os.WriteFile(keyPath, []byte(hex.EncodeToString(replacementKey)), 0600); err != nil { t.Fatal(err) }
	recovered, err := Open(configs[count-1])
	if err != nil { t.Fatalf("replacement validator could not recover: %v", err) }
	defer recovered.Close()
	if recovered.Ledger.Height() != 1 || recovered.Driver == nil || recovered.ValidatorSet.Fingerprint() != nextSet.Fingerprint() {
		t.Fatal("replacement validator did not recover the activated set at height 2")
	}
	if recovered.Driver.Snapshot().Height != 2 { t.Fatalf("recovered driver height=%d, want 2", recovered.Driver.Snapshot().Height) }
	if string(recovered.Driver.PublicKey()) != string(replacementPub) { t.Fatal("recovered driver is not using replacement validator identity") }

}
