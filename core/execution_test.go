package core

import (
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"
)

func makeExecutionTx(t *testing.T, private ed25519.PrivateKey, recipient []byte, amount, nonce uint64) Transaction {
	t.Helper()
	tx:=Transaction{Recipient:recipient,Amount:amount,Nonce:nonce}
	if err:=tx.Sign(private);err!=nil{t.Fatal(err)}
	return tx
}

func TestExecutionReceiptsAndSummary(t *testing.T) {
	alice,alicePriv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	bob,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger:=NewLedger(map[string]uint64{AccountID(alice):100})
	tx1:=makeExecutionTx(t,alicePriv,bob,30,1)
	tx2:=makeExecutionTx(t,alicePriv,alice,5,2)
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{tx1,tx2})
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	r1,err:=ledger.ReceiptByTxID(tx1.ID());if err!=nil{t.Fatal(err)}
	if r1.Status!=ReceiptStatusSuccess || r1.Code!=ReceiptCodeApplied || r1.BlockHeight!=1 || r1.TransactionIndex!=0 || r1.SenderBalanceBefore!=100 || r1.SenderBalanceAfter!=70 || r1.RecipientBalanceAfter!=30 {t.Fatalf("unexpected transfer receipt: %+v",r1)}
	r2,err:=ledger.ReceiptByTxID(tx2.ID());if err!=nil{t.Fatal(err)}
	if r2.Code!=ReceiptCodeSelfTransfer || r2.SenderBalanceAfter!=70 || r2.ResourceUnits!=ExecutionBaseUnits+ExecutionSignatureUnits+ExecutionSelfTransferUnits {t.Fatalf("unexpected self-transfer receipt: %+v",r2)}
	summary,err:=ledger.ExecutionSummary(1);if err!=nil{t.Fatal(err)}
	if summary.TransactionCount!=2 || summary.SuccessCount!=2 || summary.FailedCount!=0 || summary.TotalTransferred!=30 || summary.TotalResourceUnits!=r1.ResourceUnits+r2.ResourceUnits || summary.ReceiptRoot=="" {t.Fatalf("unexpected summary: %+v",summary)}
	if _,err:=ledger.ReceiptByTxID("missing");!errors.Is(err,ErrReceiptNotFound){t.Fatalf("expected missing receipt error, got %v",err)}
}

func TestInvalidBlockProducesNoReceiptsOrStateChanges(t *testing.T) {
	alice,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	bob,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger:=NewLedger(map[string]uint64{AccountID(alice):10})
	tx:=makeExecutionTx(t,priv,bob,11,1)
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{tx})
	before:=ledger.StateRoot()
	if err:=ledger.ApplyBlock(block);!errors.Is(err,ErrInsufficientFunds){t.Fatalf("expected insufficient funds, got %v",err)}
	if ledger.StateRoot()!=before || len(ledger.Blocks())!=1 {t.Fatal("invalid block changed canonical state")}
	if _,err:=ledger.ReceiptByTxID(tx.ID());!errors.Is(err,ErrReceiptNotFound){t.Fatalf("invalid block generated receipt: %v",err)}
}

func TestReceiptsSurvivePersistentAndBoltRecovery(t *testing.T) {
	alice,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	bob,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	genesis:=map[string]uint64{AccountID(alice):90}
	tx:=makeExecutionTx(t,priv,bob,20,1)
	t.Run("json",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.json")
		l,err:=OpenPersistentLedger(path,genesis);if err!=nil{t.Fatal(err)}
		if err:=l.ApplyBlock(NewBlock(1,l.Blocks()[0].Hash,[]Transaction{tx}));err!=nil{t.Fatal(err)}
		reopened,err:=OpenPersistentLedger(path,genesis);if err!=nil{t.Fatal(err)}
		receipt,err:=reopened.ReceiptByTxID(tx.ID());if err!=nil || receipt.TransactionID!=tx.ID(){t.Fatalf("receipt recovery failed: %+v %v",receipt,err)}
	})
	t.Run("bolt",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.db")
		l,err:=OpenBoltLedger(path,genesis);if err!=nil{t.Fatal(err)}
		if err:=l.ApplyBlock(NewBlock(1,l.Blocks()[0].Hash,[]Transaction{tx}));err!=nil{t.Fatal(err)}
		if err:=l.Close();err!=nil{t.Fatal(err)}
		reopened,err:=OpenBoltLedger(path,genesis);if err!=nil{t.Fatal(err)}
		defer reopened.Close()
		receipt,err:=reopened.ReceiptByTxID(tx.ID());if err!=nil || receipt.TransactionID!=tx.ID(){t.Fatalf("receipt recovery failed: %+v %v",receipt,err)}
	})
}
