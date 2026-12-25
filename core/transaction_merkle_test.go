package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
)

func TestTransactionMerkleProofsVerifyForOddAndEvenLeaves(t *testing.T) {
	transactions:=make([]Transaction,5)
	for i:=range transactions {
		recipient,_,err:=ed25519.GenerateKey(rand.Reader)
		if err!=nil { t.Fatal(err) }
		_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
		if err!=nil { t.Fatal(err) }
		transactions[i]=Transaction{Recipient:recipient,Amount:uint64(i+1),Nonce:1}
		if err:=transactions[i].Sign(privateKey);err!=nil { t.Fatal(err) }
	}
	block:=NewBlock(1,"parent",transactions)
	block.Hash=block.CalculateHash()
	header:=block.Header()
	if !block.VerifyHash() || !header.VerifyHash() { t.Fatal("block header did not commit to transaction Merkle root") }
	for _,tx:=range transactions {
		proof,err:=block.TransactionProof(tx.ID())
		if err!=nil { t.Fatal(err) }
		if !VerifyTransactionProof(header,proof) { t.Fatalf("transaction proof did not verify for %s",tx.ID()) }
	}
}

func TestTransactionMerkleProofRejectsTamperingAndMissingIDs(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	recipient,_,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	tx:=Transaction{Recipient:recipient,Amount:7,Nonce:1}
	if err:=tx.Sign(privateKey);err!=nil { t.Fatal(err) }
	block:=NewBlock(1,"parent",[]Transaction{tx})
	block.Hash=block.CalculateHash()
	proof,err:=block.TransactionProof(tx.ID())
	if err!=nil { t.Fatal(err) }
	replacement:="0"
	if proof.TransactionID[0]=='0' { replacement="1" }
	proof.TransactionID=replacement+proof.TransactionID[1:]
	if VerifyTransactionProof(block.Header(),proof) { t.Fatal("tampered transaction ID proof verified") }
	proof,err=block.TransactionProof(tx.ID())
	if err!=nil { t.Fatal(err) }
	proof.TotalLeaves++
	if VerifyTransactionProof(block.Header(),proof) { t.Fatal("proof with mismatched leaf count verified") }
	if _,err:=block.TransactionProof("missing");!errors.Is(err,ErrTransactionProofNotFound) { t.Fatalf("expected missing transaction proof error, got %v",err) }
}

func TestEmptyTransactionRootAndHeaderCommitment(t *testing.T) {
	block:=NewBlock(1,"parent",nil)
	block.Hash=block.CalculateHash()
	header:=block.Header()
	if header.TransactionCount!=0 || header.TransactionRoot!=transactionMerkleRoot(nil) || !header.VerifyHash() { t.Fatal("empty transaction root is invalid") }
	header.TransactionRoot="00"
	if header.VerifyHash() { t.Fatal("malformed transaction root was accepted in header") }
}
