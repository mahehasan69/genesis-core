package core

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistentLedgerReplaysAccountsAfterRestart(t *testing.T) {
	pubA, privA, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	pubB, _, err := ed25519.GenerateKey(nil); if err != nil { t.Fatal(err) }
	genesis := map[string]uint64{AccountID(pubA):100}
	path := filepath.Join(t.TempDir(),"ledger.json")
	ledger, err := OpenPersistentLedger(path, genesis); if err != nil { t.Fatal(err) }
	tx := Transaction{Recipient:pubB, Amount:35, Nonce:1}
	if err := tx.Sign(privA); err != nil { t.Fatal(err) }
	block := NewBlock(1, ledger.Blocks()[0].Hash, []Transaction{tx})
	if err := ledger.ApplyBlock(block); err != nil { t.Fatal(err) }
	reopened, err := OpenPersistentLedger(path, genesis); if err != nil { t.Fatal(err) }
	if got:=reopened.Account(AccountID(pubA)); got.Balance!=65 || got.Nonce!=1 { t.Fatalf("sender replay mismatch: %+v",got) }
	if got:=reopened.Account(AccountID(pubB)); got.Balance!=35 { t.Fatalf("recipient replay mismatch: %+v",got) }
	if len(reopened.Blocks())!=2 || reopened.Blocks()[1].Hash!=block.Hash { t.Fatal("block history did not survive restart") }
}

func TestPersistentLedgerRejectsGenesisMismatchAndCorruption(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"ledger.json")
	if _,err:=OpenPersistentLedger(path,map[string]uint64{"alice":10});err!=nil{t.Fatal(err)}
	if _,err:=OpenPersistentLedger(path,map[string]uint64{"alice":11});!errors.Is(err,ErrGenesisMismatch){t.Fatalf("expected genesis mismatch, got %v",err)}
	data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	data[len(data)/2]^=0x01
	if err:=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	if _,err:=OpenPersistentLedger(path,map[string]uint64{"alice":10});!errors.Is(err,ErrPersistentLedger){t.Fatalf("expected corruption rejection, got %v",err)}
}

func TestPersistentLedgerDoesNotPublishFailedWriteAndRequiresReopen(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"ledger.json")
	ledger,err:=OpenPersistentLedger(path,nil);if err!=nil{t.Fatal(err)}
	before:=ledger.Blocks()
	ledger.persist=func(string,persistentLedgerState)error{return errors.New("injected disk failure")}
	block:=NewBlock(1,before[0].Hash,nil)
	if err:=ledger.ApplyBlock(block);err==nil{t.Fatal("expected injected failure")}
	if len(ledger.Blocks())!=1{t.Fatal("failed write changed in-memory chain")}
	if err:=ledger.ApplyBlock(block);!errors.Is(err,ErrPersistentLedgerUnavailable){t.Fatalf("expected poisoned ledger, got %v",err)}
}

 
func TestPersistentLedgerRejectsGenesisWithDifferentStateCommitment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	genesis := map[string]uint64{"alice": 10}
	ledger, err := OpenPersistentLedger(path, genesis)
	if err != nil { t.Fatal(err) }
	state := persistentState(genesis, ledger.ledger,ledger.genesisHash,ledger.genesisValidators)
	state.Blocks[0].GenesisStateRoot = "different-initial-state"
	state.Blocks[0].Hash = state.Blocks[0].CalculateHash()
	if err := persistLedgerState(path, state); err != nil { t.Fatal(err) }
	if _, err := OpenPersistentLedger(path, genesis); err != ErrPersistentLedger {
		t.Fatalf("expected genesis state commitment mismatch to be rejected, got %v", err)
	}
}


func TestPersistentLedgerBindsDatabaseToGenesisFingerprint(t *testing.T){
	path:=filepath.Join(t.TempDir(),"genesis.json")
	hashA:="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB:="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	ledger,err:=OpenPersistentLedgerForGenesis(path,"chain","",nil)
	if err!=nil{t.Fatal(err)}
	_ = ledger
	// A non-empty fingerprint is immutable once the database is initialized.
	if _,err=OpenPersistentLedgerForGenesis(path,"chain",hashA,nil);!errors.Is(err,ErrLedgerGenesisHashMismatch){t.Fatalf("legacy fingerprint-less ledger was silently rebound: %v",err)}
	path2:=filepath.Join(t.TempDir(),"genesis-bound.json")
	if _,err=OpenPersistentLedgerForGenesis(path2,"chain",hashA,nil);err!=nil{t.Fatal(err)}
	if _,err=OpenPersistentLedgerForGenesis(path2,"chain",hashB,nil);!errors.Is(err,ErrLedgerGenesisHashMismatch){t.Fatalf("persistent ledger accepted changed genesis fingerprint: %v",err)}
}


func TestPersistentSnapshotPreservesGenesisFingerprint(t *testing.T){
	dir:=t.TempDir()
	hashA:="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB:="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	ledger,err:=OpenPersistentLedgerForGenesis(filepath.Join(dir,"source.json"),"chain",hashA,nil);if err!=nil{t.Fatal(err)}
	snapshot:=filepath.Join(dir,"snapshot.json")
	if err=ledger.ExportSnapshot(snapshot);err!=nil{t.Fatal(err)}
	_ = ledger
	if _,err=ImportSnapshotForGenesis(snapshot,filepath.Join(dir,"imported.json"),"chain",hashB,nil);!errors.Is(err,ErrLedgerGenesisHashMismatch){t.Fatalf("snapshot accepted different genesis fingerprint: %v",err)}
	imported,err:=ImportSnapshotForGenesis(snapshot,filepath.Join(dir,"imported-good.json"),"chain",hashA,nil);if err!=nil{t.Fatal(err)}
	if imported.Height()!=0{t.Fatal("imported genesis snapshot has wrong height")}
}
