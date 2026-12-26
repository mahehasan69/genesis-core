package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"
)

func chainBoundFixture(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey, ed25519.PublicKey, map[string]uint64) {
	t.Helper()
	sender, senderKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	recipient, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	return sender, senderKey, recipient, map[string]uint64{AccountID(sender):1000}
}

func TestChainBoundTransactionsCannotReplayAcrossLedgers(t *testing.T) {
	sender, key, recipient, allocations := chainBoundFixture(t)
	ledgerA, err := NewLedgerForChain("chain-A", allocations)
	if err != nil { t.Fatal(err) }
	tx := Transaction{Recipient:recipient, Amount:25, Nonce:1}
	if err := tx.SignForChain(key, "chain-B", 100, 0); err != nil { t.Fatal(err) }
	genesis := ledgerA.Blocks()[0]
	block := NewBlock(1, genesis.Hash, []Transaction{tx})
	block.BaseFeePerUnit = DefaultFeePolicy().BaseFeePerUnit
	block.Hash = block.CalculateHash()
	if err := ledgerA.ApplyBlock(block); !errors.Is(err, ErrTransactionChainMismatch) {
		t.Fatalf("cross-chain transaction was accepted: %v", err)
	}
	if ledgerA.Account(AccountID(sender)).Nonce != 0 { t.Fatal("rejected transaction changed account state") }

	tx = Transaction{Recipient:recipient, Amount:25, Nonce:1}
	if err := tx.SignForChain(key, "chain-A", 100, 0); err != nil { t.Fatal(err) }
	block,err=(BlockProducer{Ledger:ledgerA,ChainID:"chain-A",FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx},1)
	if err != nil { t.Fatalf("matching chain transaction candidate rejected: %v",err) }
	if err := ledgerA.ApplyBlock(block); err != nil { t.Fatalf("matching chain transaction rejected: %v", err) }
}

func TestChainBoundLedgerRejectsBlocksWithoutFullReceiptCommitments(t *testing.T) {
	sender,key,recipient,allocations:=chainBoundFixture(t)
	ledger,err:=NewLedgerForChain("chain-A",allocations);if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:5,Nonce:1}
	if err:=tx.SignForChain(key,"chain-A",100,0);err!=nil{t.Fatal(err)}
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{tx})
	block.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit
	block.Hash=block.CalculateHash()
	if err:=ledger.ApplyBlock(block);!errors.Is(err,ErrInvalidBlock){t.Fatalf("chain-bound ledger accepted block without full receipts: %v",err)}
	if ledger.Account(AccountID(sender)).Nonce!=0{t.Fatal("rejected block changed account state")}
}

func TestChainBoundPersistentAndBoltLedgersRejectWrongChainRecovery(t *testing.T) {
	_, _, _, allocations := chainBoundFixture(t)
	persistentPath := filepath.Join(t.TempDir(), "chain.json")
	if _, err := OpenPersistentLedgerForChain(persistentPath, "chain-A", allocations); err != nil { t.Fatal(err) }
	if _, err := OpenPersistentLedgerForChain(persistentPath, "chain-B", allocations); !errors.Is(err, ErrLedgerChainMismatch) {
		t.Fatalf("persistent ledger opened under another chain ID: %v", err)
	}

	boltPath := filepath.Join(t.TempDir(), "chain.db")
	bolt, err := OpenBoltLedgerForChain(boltPath, "chain-A", allocations)
	if err != nil { t.Fatal(err) }
	if err := bolt.Close(); err != nil { t.Fatal(err) }
	if _, err := OpenBoltLedgerForChain(boltPath, "chain-B", allocations); !errors.Is(err, ErrLedgerChainMismatch) {
		t.Fatalf("bbolt ledger opened under another chain ID: %v", err)
	}
}

func TestChainBoundFeeAwareTransactionHasChainSpecificSignature(t *testing.T) {
	_, key, recipient, _ := chainBoundFixture(t)
	a := Transaction{Recipient:recipient, Amount:1, Nonce:1}
	b := Transaction{Recipient:recipient, Amount:1, Nonce:1}
	if err := a.SignForChain(key, "chain-A", 10, 2); err != nil { t.Fatal(err) }
	if err := b.SignForChain(key, "chain-B", 10, 2); err != nil { t.Fatal(err) }
	if err := a.Verify(); err != nil { t.Fatal(err) }
	if err := b.Verify(); err != nil { t.Fatal(err) }
	if a.ID() == b.ID() { t.Fatal("identical transaction fields on different chains share an ID") }
	if _, err := (FeePolicy{BaseFeePerUnit:1}).Quote(a, EstimateResourceUnits(a)); err != nil {
		t.Fatalf("chain-bound fee-aware transaction failed fee validation: %v", err)
	}
}


func TestEconomicTransactionsAreChainBoundAndActionSigned(t *testing.T){
	sender,key,validator,_:=chainBoundFixture(t)
	tx:=Transaction{Recipient:validator,Amount:25,Nonce:1}
	if err:=tx.SignEconomicForChain(key,"chain-A",ActionBond,100,2);err!=nil{t.Fatal(err)}
	if err:=tx.Verify();err!=nil{t.Fatal(err)}
	if tx.Version!=TransactionVersionEconomic||tx.Action!=ActionBond{t.Fatal("economic action/version not retained")}
	other:=Transaction{Recipient:validator,Amount:25,Nonce:1}
	if err:=other.SignEconomicForChain(key,"chain-B",ActionBond,100,2);err!=nil{t.Fatal(err)}
	if tx.ID()==other.ID(){t.Fatal("economic transaction can replay across chains")}
	mutated:=tx
	mutated.Action=ActionUnbond
	if err:=mutated.Verify();!errors.Is(err,ErrInvalidSignature){t.Fatalf("economic action mutation not covered by signature: %v",err)}
	ledger,err:=NewLedgerForChain("chain-A",map[string]uint64{AccountID(sender):1000});if err!=nil{t.Fatal(err)}
	if err:=DefaultFeePolicy().Validate(tx);!errors.Is(err,ErrUnsupportedTransactionAction){t.Fatalf("unimplemented bond action entered fee admission: %v",err)}
	if _,err:=(BlockProducer{Ledger:ledger,ChainID:"chain-A",FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx},1);!errors.Is(err,ErrUnsupportedTransactionAction){t.Fatalf("unimplemented bond action entered block production: %v",err)}
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{tx});block.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit;block.Hash=block.CalculateHash()
	if err:=ledger.ValidateBlock(block);!errors.Is(err,ErrUnsupportedTransactionAction){t.Fatalf("unimplemented bond action was executed as a transfer: %v",err)}
	transfer:=Transaction{Recipient:validator,Amount:25,Nonce:1}
	if err:=transfer.SignEconomicForChain(key,"chain-A",ActionTransfer,100,2);err!=nil{t.Fatal(err)}
	if err:=DefaultFeePolicy().Validate(transfer);err!=nil{t.Fatalf("economic-version transfer rejected: %v",err)}
}

func TestTransferSigningResetsEconomicAction(t *testing.T){
	_,key,recipient,_:=chainBoundFixture(t)
	tx:=Transaction{Recipient:recipient,Amount:1,Nonce:1,Action:ActionBond}
	if err:=tx.SignForChain(key,"chain-A",10,0);err!=nil{t.Fatal(err)}
	if tx.Action!=ActionTransfer{t.Fatal("ordinary transfer signing retained previous economic action")}
	if err:=tx.Verify();err!=nil{t.Fatal(err)}
}
