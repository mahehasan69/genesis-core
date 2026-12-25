package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func TestReceiptMerkleProofVerifiesAndRejectsTampering(t *testing.T) {
	sender,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	txs:=make([]Transaction,5)
	for i:=range txs {
		to:=recipient
		if i==2 {to=sender}
		txs[i]=Transaction{Recipient:to,Amount:uint64(i+1),Nonce:uint64(i+1)}
		if err:=txs[i].Sign(privateKey);err!=nil{t.Fatal(err)}
	}
	block:=Block{Height:1,PreviousHash:"parent",Timestamp:1,Transactions:txs}
	block.Hash=block.CalculateHash()
	header:=block.Header()
	for _,tx:=range txs {
		proof,err:=block.ReceiptProof(tx.ID());if err!=nil{t.Fatal(err)}
		if !VerifyReceiptProof(header,proof){t.Fatalf("valid receipt proof rejected at %s",tx.ID())}
		changed:=proof;changed.Code=ReceiptCodeApplied
		if proof.Code==ReceiptCodeApplied {changed.Code=ReceiptCodeSelfTransfer}
		if VerifyReceiptProof(header,changed){t.Fatal("tampered receipt code verified")}
		changed=proof;changed.Index=(changed.Index+1)%changed.TotalLeaves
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
