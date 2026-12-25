package core

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestGenesisBlockIsDeterministicAcrossNodes(t *testing.T) {
	a:=NewLedger(map[string]uint64{"alice":100})
	b:=NewLedger(map[string]uint64{"alice":100})
	if a.Blocks()[0].Hash!=b.Blocks()[0].Hash { t.Fatal("independent nodes produced different genesis hashes") }
}

func TestApplyBlocksIsAtomicWhenLaterBlockIsInvalid(t *testing.T) {
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),map[string]uint64{"alice":100})
	if err!=nil{t.Fatal(err)}
	genesis:=ledger.Blocks()[0]
	valid:=NewBlock(1,genesis.Hash,nil)
	invalid:=NewBlock(2,"not-the-first-block-hash",nil)
	if err:=ledger.ApplyBlocks([]Block{valid,invalid});!errors.Is(err,ErrInvalidBlock){t.Fatalf("expected invalid batch, got %v",err)}
	if ledger.Height()!=0 {t.Fatalf("partial batch changed height to %d",ledger.Height())}
	reopened,err:=OpenPersistentLedger(ledger.path,map[string]uint64{"alice":100})
	if err!=nil{t.Fatal(err)}
	if reopened.Height()!=0 {t.Fatal("failed batch reached durable storage")}
}

func TestApplyBlocksPersistsWholeBatchOnce(t *testing.T) {
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),nil)
	if err!=nil{t.Fatal(err)}
	first:=NewBlock(1,ledger.Blocks()[0].Hash,nil)
	second:=NewBlock(2,first.Hash,nil)
	calls:=0
	original:=ledger.persist
	ledger.persist=func(path string,state persistentLedgerState)error{calls++;return original(path,state)}
	if err:=ledger.ApplyBlocks([]Block{first,second});err!=nil{t.Fatal(err)}
	if calls!=1 {t.Fatalf("expected one durable commit for batch, got %d",calls)}
	if ledger.Height()!=2 {t.Fatalf("expected height 2, got %d",ledger.Height())}
}
