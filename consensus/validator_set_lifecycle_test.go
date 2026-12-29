package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func lifecycleKeys(t *testing.T, count int) ([]ed25519.PrivateKey, *ValidatorSet) {
	t.Helper()
	keys := make([]ed25519.PrivateKey, count)
	validators := make([]Validator, count)
	for i := range keys {
		pub, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = private
		validators[i] = Validator{PublicKey: pub, Power: 1}
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	return keys, set
}

func TestValidatorRemovalAndReplacementTransitions(t *testing.T) {
	keys, current := lifecycleKeys(t, 3)
	removed := keys[0].Public().(ed25519.PublicKey)
	transition, reduced, err := NewValidatorSetRemoval(current, 8, [][]byte{removed})
	if err != nil { t.Fatalf("build removal: %v", err) }
	if reduced.Len() != 2 || transition.NextValidatorSetFingerprint != reduced.Fingerprint() {
		t.Fatal("removal did not produce the expected smaller set")
	}
	if _, ok := reduced.Validator(removed); ok { t.Fatal("removed validator remains in candidate set") }

	newPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	replacement, replaced, err := NewValidatorSetReplacement(current, 8, [][]byte{removed}, []Validator{{PublicKey:newPub, Power:4}})
	if err != nil { t.Fatalf("build replacement: %v", err) }
	if replaced.Len() != 3 || replacement.NextValidatorSetFingerprint != replaced.Fingerprint() {
		t.Fatal("replacement did not produce the expected validator set")
	}
	if _, ok := replaced.Validator(removed); ok { t.Fatal("replaced validator remains active in candidate set") }
	if v, ok := replaced.Validator(newPub); !ok || v.Power != 4 { t.Fatal("replacement validator or voting power missing") }

	if _, _, err := NewValidatorSetRemoval(current, 8, [][]byte{keys[0].Public().(ed25519.PublicKey), keys[1].Public().(ed25519.PublicKey), keys[2].Public().(ed25519.PublicKey)}); err == nil {
		t.Fatal("removing every validator must be rejected")
	}
	if _, _, err := NewValidatorSetRemoval(current, 8, [][]byte{[]byte("unknown")}); err == nil {
		t.Fatal("removing an unknown validator must be rejected")
	}
	if _, _, err := NewValidatorSetReplacement(current, 8, [][]byte{removed}, []Validator{{PublicKey:newPub, Power:0}}); err == nil {
		t.Fatal("replacement with zero voting power must be rejected")
	}
}

func TestDriverForHeightUsesRecoveredSetAndRejectsRemovedValidator(t *testing.T) {
	const chainID = "validator-lifecycle-recovery"
	keys, current := lifecycleKeys(t, 3)
	removedKey := keys[0].Public().(ed25519.PublicKey)
	replacementPub, replacementPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	transition, next, err := NewValidatorSetReplacement(current, 2, [][]byte{removedKey}, []Validator{{PublicKey:replacementPub, Power:1}})
	if err != nil { t.Fatal(err) }

	ledger := core.NewLedger(nil)
	genesis, err := ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(1, genesis.Hash, nil)
	block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
	block.NextValidatorSetFingerprint = next.Fingerprint()
	block.Hash = block.CalculateHash()
	votes := make([]Vote, 0, len(keys))
	for _, key := range keys {
		vote := Vote{ChainID:chainID, Height:1, Round:0, Step:Precommit, BlockHash:block.Hash}
		if err := SignVote(&vote, key); err != nil { t.Fatal(err) }
		votes = append(votes, vote)
	}
	certificate, err := BuildCommitCertificate(votes, current, chainID, 1, 0, block.Hash)
	if err != nil { t.Fatal(err) }

	historyPath := filepath.Join(t.TempDir(), "validator-sets.json")
	history, err := OpenValidatorSetHistory(historyPath, chainID, current)
	if err != nil { t.Fatal(err) }
	if err = history.Append(ValidatorSetHistoryRecord{Header:block.Header(), Certificate:certificate, Transition:transition}); err != nil {
		t.Fatalf("persist authorized replacement: %v", err)
	}
	if err = history.Close(); err != nil { t.Fatal(err) }

	// Reopen the history to prove the driver uses recovered, proof-checked state.
	recovered, err := OpenValidatorSetHistory(historyPath, chainID, current)
	if err != nil { t.Fatal(err) }
	defer recovered.Close()
	base := t.TempDir()
	cfg := DriverConfig{ChainID:chainID, Height:2, PrivateKey:keys[0],
		EnginePath:filepath.Join(base,"removed-engine.json"),
		SignerJournalPath:filepath.Join(base,"removed-signer.jsonl"),
		ValidateBlock:func(string) error { return nil }}
	if _, err = OpenDriverForHeight(cfg, recovered); err != ErrNotValidator {
		t.Fatalf("removed validator opened a height-2 driver: %v", err)
	}
	cfg.PrivateKey = replacementPrivate
	cfg.EnginePath = filepath.Join(base,"replacement-engine.json")
	cfg.SignerJournalPath = filepath.Join(base,"replacement-signer.jsonl")
	driver, err := OpenDriverForHeight(cfg, recovered)
	if err != nil { t.Fatalf("replacement validator could not open height-2 driver: %v", err) }
	defer driver.Close()
	if driver.set.Fingerprint() != next.Fingerprint() {
		t.Fatal("recovered driver did not use the authenticated replacement set")
	}
}
