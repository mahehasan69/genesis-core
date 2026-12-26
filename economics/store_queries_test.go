package economics

import (
	"crypto/ed25519"
	"encoding/hex"
	"path/filepath"
	"testing"
)

func TestStoreSummaryValidatorSetAndSupplySurviveRestart(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	publicKey := privateKey.Public().(ed25519.PublicKey)
	owner := hex.EncodeToString(publicKey)
	path := filepath.Join(t.TempDir(), "economics.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }

	changes, rewards, err := store.ApplyBlock(1, 100, []StakingOperation{{
		Owner: owner, ValidatorPublicKey: publicKey, Action: StakingBond, Amount: 25,
	}}, nil)
	if err != nil { t.Fatal(err) }
	if changes.Debits[owner] != 25 || len(changes.Credits) != 0 || rewards.TotalMinted != 0 {
		t.Fatalf("unexpected block balance changes: %+v %+v", changes, rewards)
	}
	if err := store.CheckSupply(100, 75); err != nil { t.Fatalf("supply check failed: %v", err) }

	summary, err := store.Summary()
	if err != nil { t.Fatal(err) }
	if summary.Height != 1 || summary.TotalBonded != 25 || summary.TotalUnbonding != 0 ||
		summary.ValidatorCount != 1 || summary.Root == "" {
		t.Fatalf("unexpected economic summary: %+v", summary)
	}
	validators, err := store.ValidatorSet()
	if err != nil { t.Fatal(err) }
	if len(validators) != 1 || validators[0].PublicKey != owner || validators[0].Power != 25 {
		t.Fatalf("unexpected derived validator set: %+v", validators)
	}

	reopened, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	recovered, err := reopened.Summary()
	if err != nil { t.Fatal(err) }
	if recovered != summary { t.Fatalf("summary changed after restart: before=%+v after=%+v", summary, recovered) }
	if err := reopened.CheckSupply(100, 75); err != nil { t.Fatalf("recovered supply check failed: %v", err) }
}

func TestStoreFailedEconomicBlockDoesNotPublishSummary(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	publicKey := privateKey.Public().(ed25519.PublicKey)
	owner := hex.EncodeToString(publicKey)
	store, err := OpenStore(filepath.Join(t.TempDir(), "economics.json"))
	if err != nil { t.Fatal(err) }
	if _, _, err = store.ApplyBlock(1, 100, []StakingOperation{{
		Owner: owner, ValidatorPublicKey: publicKey, Action: StakingBond, Amount: 10,
	}}, nil); err != nil { t.Fatal(err) }
	before, err := store.Summary()
	if err != nil { t.Fatal(err) }

	_, _, err = store.ApplyBlock(2, 100, []StakingOperation{{
		Owner: owner, ValidatorPublicKey: publicKey, Action: StakingUnbond, Amount: 11,
	}}, nil)
	if err == nil { t.Fatal("invalid unbond operation unexpectedly succeeded") }
	after, err := store.Summary()
	if err != nil { t.Fatal(err) }
	if after != before { t.Fatalf("failed block changed economic state: before=%+v after=%+v", before, after) }
}

func TestCheckSupplyRejectsLiquidBalanceMismatch(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "economics.json"))
	if err != nil { t.Fatal(err) }
	if err := store.CheckSupply(100, 99); err == nil { t.Fatal("supply mismatch was accepted") }
}
