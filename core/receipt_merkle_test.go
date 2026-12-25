package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"strings"
)

func TestReceiptMerkleProofVerifiesEveryFieldAndRejectsTampering(t *testing.T) {
	sender,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	ledger:=NewLedger(map[string]uint64{AccountID(sender):1000})
	txs:=make([]Transaction,5)
	for i:=range txs {
		to:=recipient
		if i==2 {to=sender}
		txs[i]=Transaction{Recipient:to,Amount:uint64(i+1),Nonce:uint64(i+1)}
		if err:=txs[i].Sign(privateKey);err!=nil{t.Fatal(err)}
	}
	block,err:=(BlockProducer{Ledger:ledger}).Produce(txs,1);if err!=nil{t.Fatal(err)}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	header:=block.Header()
	for _,tx:=range txs {
		proof,err:=block.ReceiptProof(tx.ID());if err!=nil{t.Fatal(err)}
		if !VerifyReceiptProof(header,proof){t.Fatalf("valid full receipt proof rejected at %s",tx.ID())}
		changed:=proof
		changed.Receipt.Amount++
		if VerifyReceiptProof(header,changed){t.Fatal("tampered receipt amount verified")}
		changed=proof
		changed.Receipt.SenderBalanceAfter++
		if VerifyReceiptProof(header,changed){t.Fatal("tampered receipt balance verified")}
		changed=proof
		changed.Receipt.FeeCharged++
		if VerifyReceiptProof(header,changed){t.Fatal("tampered receipt fee verified")}
		changed=proof
		changed.Index=(changed.Index+1)%changed.TotalLeaves
		if VerifyReceiptProof(header,changed){t.Fatal("tampered receipt index verified")}
	}
	if _,err:=block.ReceiptProof("00");err!=ErrReceiptProofNotFound{t.Fatalf("missing receipt error: %v",err)}
}

func TestEmptyReceiptRootIsCommittedInGenesisHeader(t *testing.T) {
	ledger:=NewLedger(nil)
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	header:=genesis.Header()
	if !header.VerifyHash() || header.ReceiptRoot!=receiptRootForReceipts(nil){t.Fatal("genesis header does not commit the canonical empty receipt root")}
	header.ReceiptRoot=strings.Repeat("0",64)
	if header.VerifyHash(){t.Fatal("header with a non-canonical empty receipt root was accepted")}
}

func TestLedgerRejectsForgedFullReceiptCommitment(t *testing.T) {
	sender,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	ledger:=NewLedger(map[string]uint64{AccountID(sender):100})
	tx:=Transaction{Recipient:recipient,Amount:10,Nonce:1}
	if err:=tx.Sign(privateKey);err!=nil{t.Fatal(err)}
	block,err:=(BlockProducer{Ledger:ledger}).Produce([]Transaction{tx},1);if err!=nil{t.Fatal(err)}
	block.Receipts[0].Amount++
	block.Hash=block.CalculateHash()
	if err:=ledger.ApplyBlock(block);err==nil{t.Fatal("ledger accepted a forged receipt commitment")}
	if ledger.Height()!=0{t.Fatal("forged receipt changed canonical state")}
}

func TestFullReceiptProofBindsAllMonetaryAndIdentityFields(t *testing.T) {
	receipt:=TransactionReceipt{TransactionID:string(make([]byte,0)),BlockHeight:4,TransactionIndex:0,Status:ReceiptStatusSuccess,Code:ReceiptCodeApplied,Sender:"sender",Recipient:"recipient",Amount:10,ResourceUnits:80,SenderBalanceBefore:100,SenderBalanceAfter:20,RecipientBalanceBefore:0,RecipientBalanceAfter:10,FeeCharged:5,BaseFeeBurned:3,PriorityFeePaid:2}
	original:=receiptLeafHash(receipt)
	mutations:=[]func(*TransactionReceipt){
		func(r *TransactionReceipt){r.Sender="other"},
		func(r *TransactionReceipt){r.Recipient="other"},
		func(r *TransactionReceipt){r.Amount++},
		func(r *TransactionReceipt){r.ResourceUnits++},
		func(r *TransactionReceipt){r.SenderBalanceBefore++},
		func(r *TransactionReceipt){r.SenderBalanceAfter++},
		func(r *TransactionReceipt){r.RecipientBalanceBefore++},
		func(r *TransactionReceipt){r.RecipientBalanceAfter++},
		func(r *TransactionReceipt){r.FeeCharged++},
		func(r *TransactionReceipt){r.BaseFeeBurned++},
		func(r *TransactionReceipt){r.PriorityFeePaid++},
		func(r *TransactionReceipt){r.BlockHeight++},
		func(r *TransactionReceipt){r.TransactionIndex++},
		func(r *TransactionReceipt){r.Status="failed"},
		func(r *TransactionReceipt){r.Code=ReceiptCodeSelfTransfer},
	}
	for i,mutate:=range mutations { changed:=receipt;mutate(&changed);if receiptLeafHash(changed)==original{t.Fatalf("receipt field mutation %d did not change leaf",i)} }
}

func TestLegacyBlockCannotProduceUnverifiableFullReceiptProof(t *testing.T) {
	sender,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:1,Nonce:1}
	if err:=tx.Sign(privateKey);err!=nil{t.Fatal(err)}
	block:=NewBlock(1,"parent",[]Transaction{tx})
	if _,err:=block.ReceiptProof(tx.ID());err!=ErrReceiptProofUnavailable{t.Fatalf("expected unavailable full receipt proof, got %v",err)}
	_ = sender
}
