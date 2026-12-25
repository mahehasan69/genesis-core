package core

import (
	"path/filepath"
	"crypto/ed25519"
	"testing"
)

func TestTransactionSignatureAndBlockApply(t *testing.T) {
	pubA, privA, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	pubB, _, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }

	ledger := NewLedger(map[string]uint64{AccountID(pubA): 100})
	tx := Transaction{Recipient: pubB, Amount: 25, Nonce: 1}
	if err := tx.Sign(privA); err != nil { t.Fatal(err) }

	block := NewBlock(1, ledger.Blocks()[0].Hash, []Transaction{tx})
	if err := ledger.ApplyBlock(block); err != nil { t.Fatal(err) }
	if got := ledger.Account(AccountID(pubA)); got.Balance != 75 || got.Nonce != 1 {
		t.Fatalf("unexpected sender state: %+v", got)
	}
	if got := ledger.Account(AccountID(pubB)); got.Balance != 25 {
		t.Fatalf("unexpected recipient state: %+v", got)
	}
}

func TestSelfTransferOnlyIncrementsNonce(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	ledger := NewLedger(map[string]uint64{AccountID(pub): 50})
	tx := Transaction{Recipient: pub, Amount: 10, Nonce: 1}
	if err := tx.Sign(priv); err != nil { t.Fatal(err) }
	block := NewBlock(1, ledger.Blocks()[0].Hash, []Transaction{tx})
	if err := ledger.ApplyBlock(block); err != nil { t.Fatal(err) }
	if got := ledger.Account(AccountID(pub)); got.Balance != 50 || got.Nonce != 1 {
		t.Fatalf("self-transfer changed funds or failed nonce: %+v", got)
	}
}

func TestBlockRejectsBrokenLink(t *testing.T) {
	ledger := NewLedger(nil)
	block := NewBlock(1, "wrong-parent", nil)
	if err := ledger.ApplyBlock(block); err != ErrInvalidBlock {
		t.Fatalf("expected ErrInvalidBlock, got %v", err)
	}
}


func TestLedgerStateRootDeterministicAndBlockCopiesAreIsolated(t *testing.T) {
	pubA, privA, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	pubB, _, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	tx := Transaction{Recipient:pubB, Amount:9, Nonce:1}
	if err := tx.Sign(privA); err != nil { t.Fatal(err) }
	ledger := NewLedger(map[string]uint64{AccountID(pubA):20})
	block := NewBlock(1, ledger.Blocks()[0].Hash, []Transaction{tx})
	if err := ledger.ApplyBlock(block); err != nil { t.Fatal(err) }
	root := ledger.StateRoot()
	if root == "" { t.Fatal("empty state root") }
	blocks := ledger.Blocks()
	blocks[1].Transactions[0].Amount = 999
	blocks[1].Transactions[0].Sender[0] ^= 0xff
	if ledger.StateRoot() != root { t.Fatal("external block mutation changed ledger state") }
	reversed := NewLedger(map[string]uint64{AccountID(pubA):20})
	if reversed.StateRoot() == "" { t.Fatal("empty genesis state root") }
	if ledger.StateRoot() == reversed.StateRoot() { t.Fatal("different account states share root") }
}

func TestPersistentLedgerStateRootSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	ledger, err := OpenPersistentLedger(path, map[string]uint64{"alice":42}); if err != nil { t.Fatal(err) }
	before := ledger.ledger.StateRoot()
	reopened, err := OpenPersistentLedger(path, map[string]uint64{"alice":42}); if err != nil { t.Fatal(err) }
	if got := reopened.ledger.StateRoot(); got != before { t.Fatalf("state root changed across restart: %s != %s", got, before) }
}
