package core

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistentLedgerIndexesAndTransactionLookup(t *testing.T) {
	pubA,privA,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	pubB,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	genesis:=map[string]uint64{AccountID(pubA):100}
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"chain.json"),genesis);if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:pubB,Amount:12,Nonce:1}
	if err:=tx.Sign(privA);err!=nil{t.Fatal(err)}
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{tx})
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	got,loc,err:=ledger.TransactionByID(tx.ID());if err!=nil{t.Fatal(err)}
	if got.ID()!=tx.ID()||loc.Height!=1||loc.Index!=0{t.Fatalf("wrong transaction lookup: %+v %+v",got,loc)}
	got.Amount=99
	again,_,err:=ledger.TransactionByID(tx.ID());if err!=nil{t.Fatal(err)}
	if again.Amount!=12{t.Fatal("lookup returned mutable internal transaction")}
	indexed,err:=ledger.BlockByHeight(1);if err!=nil||indexed.Hash!=block.Hash{t.Fatalf("block lookup failed: %v",err)}
	rangeBlocks,err:=ledger.BlocksRange(0,1);if err!=nil||len(rangeBlocks)!=2{t.Fatalf("range lookup failed: %v",err)}
	if _,err:=ledger.BlockByHeight(99);!errors.Is(err,ErrBlockNotFound){t.Fatalf("expected not found, got %v",err)}
	if _,err:=ledger.BlocksRange(0,MaxLedgerQueryRange);!errors.Is(err,ErrInvalidRange){t.Fatalf("expected bounded range, got %v",err)}
}

func TestPersistentLedgerSnapshotRoundTrip(t *testing.T) {
	pubA,privA,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	pubB,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	genesis:=map[string]uint64{AccountID(pubA):77}
	dir:=t.TempDir()
	source,err:=OpenPersistentLedger(filepath.Join(dir,"source.json"),genesis);if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:pubB,Amount:21,Nonce:1}
	if err:=tx.Sign(privA);err!=nil{t.Fatal(err)}
	block:=NewBlock(1,source.Blocks()[0].Hash,[]Transaction{tx})
	if err:=source.ApplyBlock(block);err!=nil{t.Fatal(err)}
	snapshot:=filepath.Join(dir,"snapshot.json")
	if err:=source.ExportSnapshot(snapshot);err!=nil{t.Fatal(err)}
	restored,err:=ImportSnapshot(snapshot,filepath.Join(dir,"restored.json"),genesis);if err!=nil{t.Fatal(err)}
	if restored.Height()!=source.Height()||restored.StateRoot()!=source.StateRoot(){t.Fatal("snapshot did not preserve canonical state")}
	if restored.Account(AccountID(pubB)).Balance!=21{t.Fatal("snapshot did not restore recipient balance")}
	if _,err:=ImportSnapshot(snapshot,filepath.Join(dir,"restored.json"),genesis);err==nil{t.Fatal("import overwrote existing destination")}
}

func TestSnapshotRejectsTamperingAndWrongGenesis(t *testing.T) {
	dir:=t.TempDir()
	genesis:=map[string]uint64{"alice":5}
	source,err:=OpenPersistentLedger(filepath.Join(dir,"source.json"),genesis);if err!=nil{t.Fatal(err)}
	snapshot:=filepath.Join(dir,"snapshot.json")
	if err:=source.ExportSnapshot(snapshot);err!=nil{t.Fatal(err)}
	if _,err:=ImportSnapshot(snapshot,filepath.Join(dir,"wrong.json"),map[string]uint64{"alice":6});!errors.Is(err,ErrGenesisMismatch){t.Fatalf("expected genesis mismatch, got %v",err)}
	data,err:=os.ReadFile(snapshot);if err!=nil{t.Fatal(err)}
	data[len(data)/2]^=1
	if err:=os.WriteFile(snapshot,data,0600);err!=nil{t.Fatal(err)}
	if _,err:=ImportSnapshot(snapshot,filepath.Join(dir,"tampered.json"),genesis);!errors.Is(err,ErrPersistentLedger){t.Fatalf("expected tamper rejection, got %v",err)}
}
