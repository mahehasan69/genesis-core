package core

import (
	"crypto/ed25519"
	"errors"
	"math"
	"path/filepath"
	"testing"
)

func signedAt(t *testing.T, key ed25519.PrivateKey, recipient []byte, amount, nonce uint64) Transaction {
	t.Helper()
	tx := Transaction{Recipient: recipient, Amount: amount, Nonce: nonce}
	if err := tx.Sign(key); err != nil { t.Fatal(err) }
	return tx
}

func explicitBlock(height uint64, parent string, timestamp int64, txs ...Transaction) Block {
	b := Block{Height: height, PreviousHash: parent, Timestamp: timestamp, Transactions: txs}
	b.Hash = b.CalculateHash()
	return b
}

func TestCanonicalLedgerRejectsNegativeAndRegressingTimestamps(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	l := NewLedger(map[string]uint64{AccountID(pub): 10})
	genesis := l.Blocks()[0]
	negative := explicitBlock(1, genesis.Hash, -1)
	if err := l.ApplyBlock(negative); !errors.Is(err, ErrInvalidBlockTimestamp) { t.Fatalf("expected negative timestamp rejection, got %v", err) }
	zero := explicitBlock(1, genesis.Hash, 0)
	if err := l.ApplyBlock(zero); err != nil { t.Fatalf("timestamp zero should be valid at genesis: %v", err) }
	l = NewLedger(map[string]uint64{AccountID(pub): 10})
	tx := signedAt(t, priv, bob, 1, 1)
	first := explicitBlock(1, l.Blocks()[0].Hash, 100, tx)
	if err := l.ApplyBlock(first); err != nil { t.Fatal(err) }
	beforeRoot, beforeHeight := l.StateRoot(), uint64(len(l.blocks)-1)
	second := explicitBlock(2, first.Hash, 99)
	if err := l.ApplyBlock(second); !errors.Is(err, ErrInvalidBlockTimestamp) { t.Fatalf("expected timestamp regression rejection, got %v", err) }
	if l.StateRoot() != beforeRoot || uint64(len(l.blocks)-1) != beforeHeight { t.Fatal("rejected timestamp changed canonical state") }
}

func TestCanonicalLedgerRejectsHeightAndNonceOverflow(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	l := NewLedger(map[string]uint64{AccountID(pub): 10})
	l.blocks[0].Height = math.MaxUint64
	l.blocks[0].Hash = l.blocks[0].CalculateHash()
	if err := l.ApplyBlock(explicitBlock(0, l.blocks[0].Hash, 0)); !errors.Is(err, ErrInvalidBlock) { t.Fatalf("expected height overflow rejection, got %v", err) }

	l = NewLedger(map[string]uint64{AccountID(pub): 10})
	l.accounts[AccountID(pub)] = Account{Balance: 10, Nonce: math.MaxUint64}
	tx := signedAt(t, priv, bob, 1, 0)
	if err := l.ApplyBlock(explicitBlock(1, l.Blocks()[0].Hash, 1, tx)); !errors.Is(err, ErrNonceOverflow) { t.Fatalf("expected nonce overflow rejection, got %v", err) }
	if l.Account(AccountID(pub)).Nonce != math.MaxUint64 || uint64(len(l.blocks)-1) != 0 { t.Fatal("nonce overflow changed state") }
}

func TestCanonicalLedgerRejectsRecipientBalanceOverflowAtomically(t *testing.T) {
	alice, priv, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	l := NewLedger(map[string]uint64{AccountID(alice): 10, AccountID(bob): math.MaxUint64-1})
	tx := signedAt(t, priv, bob, 2, 1)
	root := l.StateRoot()
	if err := l.ApplyBlock(explicitBlock(1, l.Blocks()[0].Hash, 1, tx)); !errors.Is(err, ErrInvalidAmount) { t.Fatalf("expected recipient overflow rejection, got %v", err) }
	if l.StateRoot() != root || uint64(len(l.blocks)-1) != 0 { t.Fatal("overflow rejection published partial state") }
	if _, err := l.ReceiptByTxID(tx.ID()); !errors.Is(err, ErrReceiptNotFound) { t.Fatalf("rejected transaction produced receipt: %v", err) }
}

func TestExecutionIsIdenticalAcrossLedgerBackends(t *testing.T) {
	alice, priv, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	genesis := map[string]uint64{AccountID(alice): 100}
	tx1 := Transaction{Recipient: bob, Amount: 12, Nonce: 1}
	if err := tx1.SignFeeAware(priv, 20, 3); err != nil { t.Fatal(err) }
	tx2 := signedAt(t, priv, alice, 5, 2)
	blocks := func(parent string) []Block {
		return []Block{explicitBlock(1, parent, 100, tx1, tx2)}
	}

	memory := NewLedger(genesis)
	memoryBlock := blocks(memory.Blocks()[0].Hash)[0]
	if err := memory.ApplyBlock(memoryBlock); err != nil { t.Fatal(err) }

	jsonLedger, err := OpenPersistentLedger(filepath.Join(t.TempDir(), "ledger.json"), genesis); if err != nil { t.Fatal(err) }
	jsonBlock := blocks(jsonLedger.Blocks()[0].Hash)[0]
	if err := jsonLedger.ApplyBlock(jsonBlock); err != nil { t.Fatal(err) }
	jsonRecovered, err := OpenPersistentLedger(jsonLedger.path, genesis); if err != nil { t.Fatal(err) }

	boltPath := filepath.Join(t.TempDir(), "ledger.db")
	boltLedger, err := OpenBoltLedger(boltPath, genesis); if err != nil { t.Fatal(err) }
	defer boltLedger.Close()
	boltBlock := blocks(boltLedger.Blocks()[0].Hash)[0]
	if err := boltLedger.ApplyBlock(boltBlock); err != nil { t.Fatal(err) }
	if err := boltLedger.Close(); err != nil { t.Fatal(err) }
	boltRecovered, err := OpenBoltLedger(boltPath, genesis)
	if err != nil { t.Fatal(err) }
	defer boltRecovered.Close()

	stores := []interface { Height() uint64; StateRoot() string; ExecutionSummary(uint64) (ExecutionSummary, error); ReceiptByTxID(string) (TransactionReceipt, error) }{memory, jsonRecovered, boltRecovered}
	var expectedRoot, expectedBlockHash, expectedReceiptRoot string
	for i, store := range stores {
		if store.Height() != 1 { t.Fatalf("backend %d height = %d", i, store.Height()) }
		summary, err := store.ExecutionSummary(1); if err != nil { t.Fatal(err) }
		if i == 0 { expectedRoot, expectedBlockHash, expectedReceiptRoot = store.StateRoot(), summary.BlockHash, summary.ReceiptRoot; continue }
		if store.StateRoot() != expectedRoot || summary.BlockHash != expectedBlockHash || summary.ReceiptRoot != expectedReceiptRoot {
			t.Fatalf("backend %d diverged: root=%s block=%s receipts=%s", i, store.StateRoot(), summary.BlockHash, summary.ReceiptRoot)
		}
		if got, err := store.ReceiptByTxID(tx1.ID()); err != nil || got.TransactionID != tx1.ID() { t.Fatalf("backend %d receipt lookup failed: %v", i, err) }
	}
}

func TestTransactionFuzzSeeds(t *testing.T) {
	f := func(version uint8, amount, nonce, feeCap, tip uint64, signature []byte) {
		tx := Transaction{Version: version, Amount: amount, Nonce: nonce, FeeCapPerUnit: feeCap, TipPerUnit: tip, Sender: make([]byte, ed25519.PublicKeySize), Recipient: make([]byte, ed25519.PublicKeySize), Signature: signature}
		_ = tx.Verify()
	}
	f(0, 1, 1, 0, 0, nil)
	f(1, math.MaxUint64, math.MaxUint64, math.MaxUint64, 0, make([]byte, ed25519.SignatureSize))
	f(255, 0, 0, 1, 2, []byte{1, 2, 3})
}


func TestValidateBlockIsNonMutatingAcrossLedgerBackends(t *testing.T) {
	const chainID="validate-block-parity"
	genesis:=map[string]uint64{}
	memory,err:=NewLedgerForChain(chainID,genesis);if err!=nil{t.Fatal(err)}
	persistent,err:=OpenPersistentLedgerForChain(filepath.Join(t.TempDir(),"ledger.json"),chainID,genesis);if err!=nil{t.Fatal(err)}
	bolt,err:=OpenBoltLedgerForChain(filepath.Join(t.TempDir(),"ledger.db"),chainID,genesis);if err!=nil{t.Fatal(err)}
	defer bolt.Close()
	backends:=[]LedgerStore{memory,persistent,bolt}
	genesisBlock,err:=memory.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	valid:=NewBlock(1,genesisBlock.Hash,nil);valid.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit;valid.AccountStateRoot,err=memory.PreviewStateRoot(valid);if err!=nil{t.Fatal(err)};valid.Hash=valid.CalculateHash()
	invalid:=NewBlock(1,genesisBlock.Hash,[]Transaction{{}});invalid.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit;invalid.Hash=invalid.CalculateHash()
	for i,backend:=range backends{
		beforeRoot:=backend.StateRoot()
		if err:=backend.ValidateBlock(valid);err!=nil{t.Fatalf("backend %d rejected valid block: %v",i,err)}
		if backend.Height()!=0||backend.StateRoot()!=beforeRoot{t.Fatalf("backend %d mutated after valid preflight",i)}
		if err:=backend.ValidateBlock(invalid);err==nil{t.Fatalf("backend %d accepted invalid execution",i)}
		if backend.Height()!=0||backend.StateRoot()!=beforeRoot{t.Fatalf("backend %d mutated after invalid preflight",i)}
	}
}
