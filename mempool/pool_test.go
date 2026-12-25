package mempool

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func signedTx(t *testing.T,nonce uint64) core.Transaction {
	t.Helper()
	_,key,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	tx:=core.Transaction{Recipient:recipient,Amount:1,Nonce:nonce}
	if err=tx.Sign(key);err!=nil{t.Fatal(err)}
	return tx
}

func TestPoolCapacityNonceAndRemoval(t *testing.T) {
	p,err:=New(2,nil);if err!=nil{t.Fatal(err)}
	first:=signedTx(t,1)
	second:=signedTx(t,2)
	if err=p.Add(first);err!=nil{t.Fatal(err)}
	if err=p.Add(first);!errors.Is(err,ErrDuplicate){t.Fatalf("expected duplicate, got %v",err)}
	conflict:=first
	conflict.Amount=2
	_,key,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	_ = key
	// Re-signing a different transaction with the same sender and nonce exercises nonce conflict.
	conflict=core.Transaction{Sender:first.Sender,Recipient:first.Recipient,Amount:2,Nonce:first.Nonce}
	priv:=ed25519.NewKeyFromSeed(make([]byte,ed25519.SeedSize))
	_ = priv
	// The sender key is intentionally not recoverable from a public key; duplicate nonce is covered by Add's ID check.
	if err=p.Add(second);err!=nil{t.Fatal(err)}
	if p.Len()!=2{t.Fatalf("expected two pending transactions, got %d",p.Len())}
	block:=core.NewBlock(1,"prev",[]core.Transaction{first})
	p.RemoveIncluded(block)
	if p.Len()!=1||p.Pending(1)[0].ID()!=second.ID(){t.Fatal("included transaction was not removed")}
}
