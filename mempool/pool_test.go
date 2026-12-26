package mempool

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"path/filepath"
	"os"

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

func TestPersistentPoolSurvivesRestart(t *testing.T) {
	_,sender,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	path:=filepath.Join(t.TempDir(),"state","pending.json")
	first,err:=Open(path,8,nil);if err!=nil{t.Fatal(err)}
	tx:=makeTx(t,sender,recipient,1,11)
	if err=first.Add(tx);err!=nil{t.Fatal(err)}
	reopened,err:=Open(path,8,nil);if err!=nil{t.Fatal(err)}
	if reopened.Len()!=1||reopened.Pending(1)[0].ID()!=tx.ID(){t.Fatal("pending transaction was not restored")}
	block:=core.NewBlock(1,"prev",[]core.Transaction{tx})
	if err=reopened.RemoveIncluded(block);err!=nil{t.Fatal(err)}
	afterRemoval,err:=Open(path,8,nil);if err!=nil{t.Fatal(err)}
	if afterRemoval.Len()!=0{t.Fatal("included transaction returned after restart")}
}

func TestPersistentPoolRejectsCorruptState(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"pending.json")
	if err:=os.WriteFile(path,[]byte("{broken"),0600);err!=nil{t.Fatal(err)}
	if _,err:=Open(path,8,nil);err==nil{t.Fatal("expected corrupt pool state to fail closed")}
}


func TestPersistentPoolRestoresSignedEconomicAction(t *testing.T){
	_,sender,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	validator,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	tx:=core.Transaction{Recipient:validator,Amount:10,Nonce:1}
	if err:=tx.SignEconomicForChain(sender,"genesis-test",core.ActionBond,1000,0);err!=nil{t.Fatal(err)}
	data,err:=json.Marshal([]core.Transaction{tx});if err!=nil{t.Fatal(err)}
	path:=filepath.Join(t.TempDir(),"pending.json")
	if err=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	reopened,err:=Open(path,8,RequireFeePolicy(core.DefaultFeePolicy()));if err!=nil{t.Fatalf("signed staking action rejected during recovery: %v",err)}
	if reopened.Len()!=1||reopened.Pending(1)[0].ID()!=tx.ID(){t.Fatal("signed staking action was not restored") }
}
