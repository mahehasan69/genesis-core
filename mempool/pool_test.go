package mempool

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func makeTx(t *testing.T, sender ed25519.PrivateKey, recipient ed25519.PublicKey, nonce, amount uint64) core.Transaction {
	t.Helper()
	tx:=core.Transaction{Recipient:recipient,Amount:amount,Nonce:nonce}
	if err:=tx.Sign(sender);err!=nil{t.Fatal(err)}
	return tx
}

func TestPoolCapacityNonceAndRemoval(t *testing.T) {
	_,sender,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	p,err:=New(2,nil);if err!=nil{t.Fatal(err)}
	first:=makeTx(t,sender,recipient,1,1)
	conflict:=makeTx(t,sender,recipient,1,2)
	second:=makeTx(t,sender,recipient,2,3)
	if err=p.Add(first);err!=nil{t.Fatal(err)}
	if err=p.Add(first);!errors.Is(err,ErrDuplicate){t.Fatalf("expected duplicate, got %v",err)}
	if err=p.Add(conflict);!errors.Is(err,ErrNonceConflict){t.Fatalf("expected nonce conflict, got %v",err)}
	if err=p.Add(second);err!=nil{t.Fatal(err)}
	if p.Len()!=2{t.Fatalf("expected two pending transactions, got %d",p.Len())}
	block:=core.NewBlock(1,"prev",[]core.Transaction{first})
	p.RemoveIncluded(block)
	if p.Len()!=1||p.Pending(1)[0].ID()!=second.ID(){t.Fatal("included transaction was not removed")}
	if err=p.Add(makeTx(t,sender,recipient,3,4));err!=nil{t.Fatal(err)}
	if err=p.Add(makeTx(t,sender,recipient,4,5));!errors.Is(err,ErrFull){t.Fatalf("expected capacity error, got %v",err)}
}
