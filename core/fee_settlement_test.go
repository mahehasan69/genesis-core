package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"
)

func TestBlockSettlementChargesBurnsAndPaysPriorityFee(t *testing.T) {
	alice, aliceKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	proposer, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	genesis := map[string]uint64{AccountID(alice):10000}
	ledger, err := NewLedgerForChain("fee-settlement-test", genesis)
	if err != nil { t.Fatal(err) }
	policy := DefaultFeePolicy()
	tx := Transaction{Recipient:bob, Amount:10, Nonce:1}
	if err := tx.SignForChain(aliceKey, "fee-settlement-test", 100, 2); err != nil { t.Fatal(err) }
	producer := BlockProducer{Ledger:ledger, ChainID:"fee-settlement-test", ProducerPublicKey:proposer, FeePolicy:policy}
	block, err := producer.Produce([]Transaction{tx}, 1)
	if err != nil { t.Fatal(err) }
	if block.BaseFeePerUnit != policy.BaseFeePerUnit || AccountID(block.ProducerPublicKey) != AccountID(proposer) { t.Fatal("block omitted committed settlement parameters") }
	if err := ledger.ApplyBlock(block); err != nil { t.Fatal(err) }
	units := EstimateResourceUnits(tx)
	baseBurn := policy.BaseFeePerUnit * units
	priority := uint64(2) * units
	fee := baseBurn + priority
	if got := ledger.Account(AccountID(alice)).Balance; got != 10000-10-fee { t.Fatalf("sender balance=%d, want %d", got, 10000-10-fee) }
	if got := ledger.Account(AccountID(bob)).Balance; got != 10 { t.Fatalf("recipient balance=%d, want 10", got) }
	if got := ledger.Account(AccountID(proposer)).Balance; got != priority { t.Fatalf("proposer balance=%d, want %d", got, priority) }
	receipt, err := ledger.ReceiptByTxID(tx.ID())
	if err != nil { t.Fatal(err) }
	if receipt.FeeCharged != fee || receipt.BaseFeeBurned != baseBurn || receipt.PriorityFeePaid != priority { t.Fatalf("incorrect fee receipt: %+v", receipt) }
	summary, err := ledger.ExecutionSummary(1)
	if err != nil { t.Fatal(err) }
	if summary.TotalFeesCharged != fee || summary.TotalBaseFeeBurned != baseBurn || summary.TotalPriorityFees != priority { t.Fatalf("incorrect fee summary: %+v", summary) }
	if ledger.Account(AccountID(alice)).Balance+ledger.Account(AccountID(bob)).Balance+ledger.Account(AccountID(proposer)).Balance != 10000-baseBurn {
		t.Fatal("base fee was not burned from total account balances")
	}
	supply, err := ledger.SupplySummary()
	if err != nil { t.Fatal(err) }
	if supply.InitialSupply != 10000 || supply.CirculatingSupply != 10000-baseBurn || supply.BurnedSupply != baseBurn || supply.MintedSupply != 0 || !supply.InvariantValid {
		t.Fatalf("incorrect supply invariant: %+v", supply)
	}
}

func TestFeeSettlementRejectsUnderfundedAndWrongBaseFeeAtomically(t *testing.T) {
	alice, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	proposer, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	ledger, err := NewLedgerForChain("fee-atomic-test", map[string]uint64{AccountID(alice):1000})
	if err != nil { t.Fatal(err) }
	tx := Transaction{Recipient:bob, Amount:50, Nonce:1}
	if err := tx.SignForChain(key, "fee-atomic-test", 100, 2); err != nil { t.Fatal(err) }
	before := ledger.StateRoot()
	block, err := (BlockProducer{Ledger:ledger, ChainID:"fee-atomic-test", ProducerPublicKey:proposer, FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx}, 1)
	if err != nil { t.Fatal(err) }
	block.BaseFeePerUnit++
	block.Hash = block.CalculateHash()
	if err := ledger.ApplyBlock(block); !errors.Is(err, ErrInvalidBlock) { t.Fatalf("wrong base fee accepted: %v", err) }
	if ledger.StateRoot()!=before || ledger.Height()!=0 { t.Fatal("invalid fee block changed state") }
	poor, poorKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	poorLedger, err := NewLedgerForChain("fee-atomic-test", map[string]uint64{AccountID(poor):70})
	if err != nil { t.Fatal(err) }
	poorTx := Transaction{Recipient:bob, Amount:50, Nonce:1}
	if err := poorTx.SignForChain(poorKey, "fee-atomic-test", 100, 2); err != nil { t.Fatal(err) }
	if _, err := (BlockProducer{Ledger:poorLedger, ChainID:"fee-atomic-test", ProducerPublicKey:proposer, FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{poorTx}, 1); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("transaction without amount plus fee was accepted: %v", err)
	}
}

func TestFeeSettlementSurvivesPersistentAndBoltRecovery(t *testing.T) {
	alice, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	proposer, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	genesis := map[string]uint64{AccountID(alice):10000}
	tx := Transaction{Recipient:bob, Amount:5, Nonce:1}
	if err := tx.SignForChain(key, "fee-recovery-test", 100, 1); err != nil { t.Fatal(err) }
	produce := func(ledger LedgerStore) Block {
		block, e := (BlockProducer{Ledger:ledger, ChainID:"fee-recovery-test", ProducerPublicKey:proposer, FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx}, 1)
		if e != nil { t.Fatal(e) }
		return block
	}
	t.Run("json",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.json")
		l,e:=OpenPersistentLedgerForChain(path,"fee-recovery-test",genesis);if e!=nil{t.Fatal(e)}
		if e=l.ApplyBlock(produce(l));e!=nil{t.Fatal(e)}
		r,e:=OpenPersistentLedgerForChain(path,"fee-recovery-test",genesis);if e!=nil{t.Fatal(e)}
		if r.Account(AccountID(proposer)).Balance==0 {t.Fatal("priority fee not recovered")}
		supply,e:=r.SupplySummary();if e!=nil || !supply.InvariantValid {t.Fatalf("JSON supply invariant failed after replay: %+v %v",supply,e)}
		proof,e:=r.AccountProof(AccountID(proposer));if e!=nil || !VerifyAccountProof(r.StateRoot(),proof) {t.Fatalf("JSON account proof failed after replay: %v",e)}
		block,e:=r.BlockByHeight(1);if e!=nil{t.Fatal(e)}
		txProof,e:=block.TransactionProof(tx.ID());if e!=nil || !VerifyTransactionProof(block.Header(),txProof){t.Fatalf("JSON transaction proof failed after replay: %v",e)}
	})
	t.Run("bolt",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.db")
		l,e:=OpenBoltLedgerForChain(path,"fee-recovery-test",genesis);if e!=nil{t.Fatal(e)}
		if e=l.ApplyBlock(produce(l));e!=nil{t.Fatal(e)}
		if e=l.Close();e!=nil{t.Fatal(e)}
		r,e:=OpenBoltLedgerForChain(path,"fee-recovery-test",genesis);if e!=nil{t.Fatal(e)}
		defer r.Close()
		if r.Account(AccountID(proposer)).Balance==0 {t.Fatal("priority fee not recovered")}
		supply,e:=r.SupplySummary();if e!=nil || !supply.InvariantValid {t.Fatalf("bbolt supply invariant failed after replay: %+v %v",supply,e)}
		proof,e:=r.AccountProof(AccountID(proposer));if e!=nil || !VerifyAccountProof(r.StateRoot(),proof) {t.Fatalf("bbolt account proof failed after replay: %v",e)}
		block,e:=r.BlockByHeight(1);if e!=nil{t.Fatal(e)}
		txProof,e:=block.TransactionProof(tx.ID());if e!=nil || !VerifyTransactionProof(block.Header(),txProof){t.Fatalf("bbolt transaction proof failed after replay: %v",e)}
	})
}

 
func TestBlockHashCommitsProducerAndBaseFee(t *testing.T) {
	alice, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	producerA, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	producerB, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	ledger, err := NewLedgerForChain("block-fee-hash-test", map[string]uint64{AccountID(alice):10000})
	if err != nil { t.Fatal(err) }
	tx := Transaction{Recipient:bob, Amount:1, Nonce:1}
	if err := tx.SignForChain(key, "block-fee-hash-test", 100, 1); err != nil { t.Fatal(err) }
	block, err := (BlockProducer{Ledger:ledger, ChainID:"block-fee-hash-test", ProducerPublicKey:producerA, FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx}, 1)
	if err != nil { t.Fatal(err) }
	changedProducer := cloneBlockData(block)
	changedProducer.ProducerPublicKey = append([]byte(nil), producerB...)
	if changedProducer.CalculateHash() == block.Hash { t.Fatal("producer identity was not committed by block hash") }
	changedBaseFee := cloneBlockData(block)
	changedBaseFee.BaseFeePerUnit++
	if changedBaseFee.CalculateHash() == block.Hash { t.Fatal("base fee was not committed by block hash") }
	if !block.VerifyHash() { t.Fatal("candidate block hash did not verify") }
}
