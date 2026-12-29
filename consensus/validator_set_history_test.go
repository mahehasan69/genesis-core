package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func makeHistoryTransition(t *testing.T, chainID string, height uint64, oldSet *ValidatorSet, oldKeys []ed25519.PrivateKey, nextSet *ValidatorSet) ValidatorSetHistoryRecord {
	t.Helper()
	ledger := core.NewLedger(nil)
	parent, err := ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(height, parent.Hash, nil)
	block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
	block.NextValidatorSetFingerprint = nextSet.Fingerprint()
	block.Hash = block.CalculateHash()
	votes := make([]Vote, 0, len(oldKeys))
	for _, key := range oldKeys {
		vote := Vote{ChainID:chainID, Height:height, Round:0, Step:Precommit, BlockHash:block.Hash}
		if err = SignVote(&vote, key); err != nil { t.Fatal(err) }
		votes = append(votes, vote)
	}
	certificate, err := BuildCommitCertificate(votes, oldSet, chainID, height, 0, block.Hash)
	if err != nil { t.Fatal(err) }
	validators := nextSet.Validators()
	return ValidatorSetHistoryRecord{
		Header:block.Header(), Certificate:certificate,
		Transition:ValidatorSetTransition{
			ActivationHeight:height+1,
			PreviousValidatorSetFingerprint:oldSet.Fingerprint(),
			NextValidatorSetFingerprint:nextSet.Fingerprint(),
			Validators:validators,
		},
	}
}

func makeHistorySet(t *testing.T, count int) (*ValidatorSet, []ed25519.PrivateKey) {
	t.Helper()
	keys := make([]ed25519.PrivateKey, count)
	validators := make([]Validator, count)
	for i := range keys {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = priv
		validators[i] = Validator{PublicKey:pub, Power:uint64(i+1)}
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	return set, keys
}

func TestValidatorSetHistoryPersistsAndSelectsByActivationHeight(t *testing.T) {
	const chainID = "validator-history-persistence"
	initial, initialKeys := makeHistorySet(t, 4)
	next, _ := makeHistorySet(t, 4)
	path := filepath.Join(t.TempDir(), "consensus", "validator-sets.json")
	history, err := OpenValidatorSetHistory(path, chainID, initial)
	if err != nil { t.Fatal(err) }
	record := makeHistoryTransition(t, chainID, 7, initial, initialKeys, next)
	if err = history.Append(record); err != nil { t.Fatal(err) }
	if history.LastTransitionHeight() != 7 { t.Fatalf("last transition height = %d", history.LastTransitionHeight()) }
	before, err := history.SetForHeight(7)
	if err != nil || before.Fingerprint() != initial.Fingerprint() { t.Fatal("transition activated before its activation height") }
	after, err := history.SetForHeight(8)
	if err != nil || after.Fingerprint() != next.Fingerprint() { t.Fatal("transition did not activate at height 8") }
	if got := history.ActiveSet().Fingerprint(); got != next.Fingerprint() { t.Fatalf("active set = %s", got) }
	records, err := history.RecordsFrom(1, 10)
	if err != nil || len(records) != 1 { t.Fatalf("history records = %d, err=%v", len(records), err) }
	if err = history.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenValidatorSetHistory(path, chainID, initial)
	if err != nil { t.Fatalf("reopen history: %v", err) }
	defer reopened.Close()
	if reopened.LastTransitionHeight() != 7 || reopened.ActiveSet().Fingerprint() != next.Fingerprint() {
		t.Fatal("recovered history did not restore the committed validator set")
	}
	if info, statErr := os.Stat(path); statErr != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("history file permissions are not private: info=%v err=%v", info, statErr)
	}
}

func TestValidatorSetHistoryRejectsInvalidAndReplayedTransitions(t *testing.T) {
	const chainID = "validator-history-rejections"
	initial, keys := makeHistorySet(t, 4)
	next, _ := makeHistorySet(t, 4)
	history, err := OpenValidatorSetHistory(filepath.Join(t.TempDir(), "history.json"), chainID, initial)
	if err != nil { t.Fatal(err) }
	defer history.Close()
	record := makeHistoryTransition(t, chainID, 3, initial, keys, next)
	bad := cloneValidatorSetHistoryRecord(record)
	bad.Transition.ActivationHeight++
	if err = history.Append(bad); !errors.Is(err, ErrInvalidValidatorSetTransition) { t.Fatalf("bad activation accepted: %v", err) }
	if history.LastTransitionHeight() != 0 || history.ActiveSet().Fingerprint() != initial.Fingerprint() {
		t.Fatal("rejected transition mutated active history")
	}
	if err = history.Append(record); err != nil { t.Fatal(err) }
	if err = history.Append(record); !errors.Is(err, ErrInvalidValidatorSetTransition) {
		t.Fatalf("replayed transition accepted: %v", err)
	}
	wrongGenesis, _ := makeHistorySet(t, 4)
	if _, err = OpenValidatorSetHistory(history.path, chainID, wrongGenesis); !errors.Is(err, ErrValidatorSetHistory) {
		t.Fatalf("history opened with a different genesis set: %v", err)
	}
}

func TestValidatorSetHistoryDetectsCorruptionAndDefendsCopies(t *testing.T) {
	const chainID = "validator-history-corruption"
	initial, keys := makeHistorySet(t, 4)
	next, _ := makeHistorySet(t, 4)
	path := filepath.Join(t.TempDir(), "history.json")
	history, err := OpenValidatorSetHistory(path, chainID, initial)
	if err != nil { t.Fatal(err) }
	record := makeHistoryTransition(t, chainID, 2, initial, keys, next)
	if err = history.Append(record); err != nil { t.Fatal(err) }
	records, err := history.RecordsFrom(1, 10)
	if err != nil { t.Fatal(err) }
	records[0].Transition.Validators[0].Power++
	records[0].Certificate.Votes[0].Signature[0] ^= 0xff
	active := history.ActiveSet()
	validator := active.Validators()[0]
	validator.PublicKey[0] ^= 0xff
	if active.Fingerprint() != next.Fingerprint() { t.Fatal("caller mutated active validator set") }
	if err = history.Close(); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	data[len(data)/2] ^= 0x01
	if err = os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	if _, err = OpenValidatorSetHistory(path, chainID, initial); !errors.Is(err, ErrValidatorSetHistory) {
		t.Fatalf("corrupted history accepted: %v (fingerprint %s)", err, hex.EncodeToString([]byte{1}))
	}
}
