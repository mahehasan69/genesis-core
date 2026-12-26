package core

import (
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"

	"go.etcd.io/bbolt"
)

func TestBoltLedgerRestartAndIndexes(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"data","genesis.db")
	alicePublic,alicePrivate,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	bobPublic,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	genesis:=map[string]uint64{AccountID(alicePublic):100}
	ledger,err:=OpenBoltLedger(path,genesis);if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:bobPublic,Amount:25,Nonce:1}
	if err:=tx.Sign(alicePrivate);err!=nil{t.Fatal(err)}
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{tx})
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if got:=ledger.Account(AccountID(bobPublic)).Balance;got!=25{t.Fatalf("bob balance %d",got)}
	locationTx,location,err:=ledger.TransactionByID(tx.ID());if err!=nil{t.Fatal(err)}
	if location.Height!=1 || location.Index!=0 || locationTx.ID()!=tx.ID(){t.Fatal("transaction index mismatch")}
	root:=ledger.StateRoot()
	if err:=ledger.Close();err!=nil{t.Fatal(err)}
	ledger,err=OpenBoltLedger(path,genesis);if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	if ledger.Height()!=1 || ledger.StateRoot()!=root{t.Fatal("recovered ledger tip/state mismatch")}
	if _,_,err:=ledger.TransactionByID(tx.ID());err!=nil{t.Fatal(err)}
	if got:=ledger.Account(AccountID(bobPublic)).Balance;got!=25{t.Fatalf("recovered bob balance %d",got)}
}

func TestBoltLedgerAtomicBatchAndRollback(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"genesis.db")
	ledger,err:=OpenBoltLedger(path,nil);if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	genesis:=ledger.Blocks()[0]
	first:=NewBlock(1,genesis.Hash,nil)
	second:=NewBlock(2,"wrong-parent",nil)
	if err:=ledger.ApplyBlocks([]Block{first,second});!errors.Is(err,ErrInvalidBlock){t.Fatalf("expected invalid batch, got %v",err)}
	if ledger.Height()!=0{t.Fatalf("invalid batch changed height: %d",ledger.Height())}
	if err:=ledger.ApplyBlocks([]Block{first,NewBlock(2,first.Hash,nil)});err!=nil{t.Fatal(err)}
	if ledger.Height()!=2{t.Fatalf("expected height 2, got %d",ledger.Height())}
}

func TestBoltLedgerRejectsWrongGenesisAndCorruptIndex(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"genesis.db")
	ledger,err:=OpenBoltLedger(path,map[string]uint64{"alice":10});if err!=nil{t.Fatal(err)}
	if err:=ledger.Close();err!=nil{t.Fatal(err)}
	if _,err:=OpenBoltLedger(path,map[string]uint64{"alice":11});!errors.Is(err,ErrGenesisMismatch){t.Fatalf("expected genesis mismatch, got %v",err)}
	db,err:=bbolt.Open(path,0600,nil);if err!=nil{t.Fatal(err)}
	err=db.Update(func(tx *bbolt.Tx)error{return tx.Bucket(boltAccountsBucket).Put([]byte("alice"),[]byte("not-json"))})
	if err!=nil{t.Fatal(err)}
	if err:=db.Close();err!=nil{t.Fatal(err)}
	if _,err:=OpenBoltLedger(path,map[string]uint64{"alice":10});!errors.Is(err,ErrPersistentLedger){t.Fatalf("expected corrupt index rejection, got %v",err)}
}

func TestBoltLedgerCloseIsIdempotent(t *testing.T) {
	ledger,err:=OpenBoltLedger(filepath.Join(t.TempDir(),"genesis.db"),nil);if err!=nil{t.Fatal(err)}
	if err:=ledger.Close();err!=nil{t.Fatal(err)}
	if err:=ledger.Close();err!=nil{t.Fatal(err)}
	if err:=ledger.ApplyBlock(NewBlock(1,ledger.Blocks()[0].Hash,nil));!errors.Is(err,ErrBoltLedgerClosed){t.Fatalf("expected closed error, got %v",err)}
}


func TestBoltLedgerBindsDatabaseToGenesisFingerprint(t *testing.T){
	path:=filepath.Join(t.TempDir(),"genesis.db")
	hashA:="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB:="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	ledger,err:=OpenBoltLedgerForGenesis(path,"economic-chain",hashA,map[string]uint64{"alice":10});if err!=nil{t.Fatal(err)}
	if err=ledger.Close();err!=nil{t.Fatal(err)}
	if _,err=OpenBoltLedgerForGenesis(path,"economic-chain",hashB,map[string]uint64{"alice":10});!errors.Is(err,ErrLedgerGenesisHashMismatch){t.Fatalf("ledger accepted changed genesis fingerprint: %v",err)}
	ledger,err=OpenBoltLedgerForGenesis(path,"economic-chain",hashA,map[string]uint64{"alice":10});if err!=nil{t.Fatalf("original genesis fingerprint failed to reopen: %v",err)}
	_ = ledger.Close()
}
