package core

import (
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
