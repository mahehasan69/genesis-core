package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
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
}
