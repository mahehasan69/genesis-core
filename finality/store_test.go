package finality

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"os"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/lightclient"
)

func finalityFixture(t *testing.T)(Config,[]ed25519.PrivateKey,core.BlockHeader){
	t.Helper()
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	ledger,err:=core.NewLedgerForChain("finality-test",nil);if err!=nil{t.Fatal(err)}
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.AccountStateRoot,err=ledger.PreviewStateRoot(block);if err!=nil{t.Fatal(err)};block.Hash=block.CalculateHash()
	return Config{Path:filepath.Join(t.TempDir(),"finality.json"),ChainID:"finality-test",TrustedHeight:0,TrustedHash:genesis.Hash,InitialValidatorSet:set},keys,block.Header()
}

func makeFinalizedEntry(t *testing.T,header core.BlockHeader,set *consensus.ValidatorSet,keys []ed25519.PrivateKey)lightclient.FinalizedHeader{
	t.Helper()
	votes:=make([]consensus.Vote,3)
	for i:=range votes{votes[i]=consensus.Vote{ChainID:"finality-test",Height:header.Height,Round:0,Step:consensus.Precommit,BlockHash:header.Hash};if err:=consensus.SignVote(&votes[i],keys[i]);err!=nil{t.Fatal(err)}}
	certificate,err:=consensus.BuildCommitCertificate(votes,set,"finality-test",header.Height,0,header.Hash);if err!=nil{t.Fatal(err)}
	return lightclient.FinalizedHeader{Header:header,Certificate:certificate}
}

func TestStorePersistsAndRecoversFinalizedHeaders(t *testing.T){
	cfg,keys,header:=finalityFixture(t)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	entry:=makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys)
	if err:=store.Append(entry);err!=nil{t.Fatal(err)}
	if height,hash:=store.Latest();height!=1||hash!=header.Hash{t.Fatalf("latest=%d/%s",height,hash)}
	if err:=store.Append(entry);err!=nil{t.Fatalf("exact finalized retry not idempotent: %v",err)}
	reopened,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	if height,hash:=reopened.Latest();height!=1||hash!=header.Hash{t.Fatalf("recovered latest=%d/%s",height,hash)}
	got,err:=reopened.Entry(1);if err!=nil{t.Fatal(err)}
	if got.Header.Hash!=header.Hash{t.Fatal("recovered finalized header differs")}
	got.Header.Hash="mutated"
	again,err:=reopened.Entry(1);if err!=nil{t.Fatal(err)}
	if again.Header.Hash!=header.Hash{t.Fatal("Entry returned mutable internal state")}
}

func TestStoreRejectsConflictingFinalityAndHeightGaps(t *testing.T){
	cfg,keys,header:=finalityFixture(t)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	gap:=header;gap.Height=2;gap.PreviousHash=header.Hash;gap.Hash=gap.CalculateHash()
	if err:=store.Append(makeFinalizedEntry(t,gap,cfg.InitialValidatorSet,keys));!errors.Is(err,ErrFinalityGap){t.Fatalf("height gap accepted: %v",err)}
	if err:=store.Append(makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys));err!=nil{t.Fatal(err)}
	conflict:=header;conflict.Timestamp++;conflict.Hash=conflict.CalculateHash()
	conflictingEntry:=makeFinalizedEntry(t,conflict,cfg.InitialValidatorSet,keys)
	if err:=store.Append(conflictingEntry);!errors.Is(err,ErrFinalityConflict){t.Fatalf("conflicting finalized block accepted: %v",err)}
	if height,hash:=store.Latest();height!=1||hash!=header.Hash{t.Fatal("conflict changed canonical finalized tip")}
}

func TestStoreRejectsCorruptArchiveAndWrongTrustAnchor(t *testing.T){
	cfg,keys,header:=finalityFixture(t)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	if err:=store.Append(makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys));err!=nil{t.Fatal(err)}
	data,err:=os.ReadFile(cfg.Path);if err!=nil{t.Fatal(err)}
	data[len(data)/2]^=0xff
	if err:=os.WriteFile(cfg.Path,data,0600);err!=nil{t.Fatal(err)}
	if _,err:=Open(cfg);!errors.Is(err,ErrInvalidState){t.Fatalf("corrupt archive accepted: %v",err)}
	cfg.TrustedHash=strings.Repeat("0",64)
	if _,err:=Open(cfg);!errors.Is(err,ErrInvalidState){t.Fatalf("archive opened under a different trust anchor: %v",err)}
}


func TestStoreDoesNotPublishWhenArchivePersistenceFails(t *testing.T){
	cfg,keys,header:=finalityFixture(t)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	if err:=os.Remove(cfg.Path);err!=nil{t.Fatal(err)}
	if err:=os.Mkdir(cfg.Path,0700);err!=nil{t.Fatal(err)}
	entry:=makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys)
	if err:=store.Append(entry);err==nil{t.Fatal("expected archive persistence failure")}
	if height,hash:=store.Latest();height!=cfg.TrustedHeight||hash!=cfg.TrustedHash{t.Fatalf("failed persistence published finality: %d/%s",height,hash)}
}


type failApplyLedger struct {
	core.LedgerStore
	err error
}
func (l failApplyLedger) ApplyBlock(block core.Block)error{return l.err}

func TestApplyFinalizedBlockArchivesFirstAndRecoversAfterLedgerFailure(t *testing.T){
	cfg,keys,header:=finalityFixture(t)
	ledger,err:=core.NewLedgerForChain("finality-test",nil)
	if err!=nil{t.Fatal(err)}
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.AccountStateRoot,err=ledger.PreviewStateRoot(block);if err!=nil{t.Fatal(err)};block.Hash=block.CalculateHash()
	if block.Hash!=header.Hash{t.Fatal("fixture block hash mismatch")}
	if err:=ledger.ValidateBlock(block);err!=nil{t.Fatalf("preflight valid finalized block: %v (height=%d prev=%s timestamp=%d basefee=%d verify=%v)",err,block.Height,block.PreviousHash,block.Timestamp,block.BaseFeePerUnit,block.VerifyHash())}
	entry:=makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	injected:=errors.New("simulated ledger write failure")
	if err:=store.ApplyFinalizedBlock(failApplyLedger{LedgerStore:ledger,err:injected},block,entry.Certificate,nil);!errors.Is(err,injected){t.Fatalf("expected simulated ledger failure, got %v",err)}
	if height,hash:=store.Latest();height!=1||hash!=block.Hash{t.Fatal("finality certificate was not archived before ledger write")}
	if ledger.Height()!=0{t.Fatal("failed ledger write changed canonical ledger")}
	if err:=store.ApplyFinalizedBlock(ledger,block,entry.Certificate,nil);err!=nil{t.Fatalf("retry did not recover ledger application: %v",err)}
	if ledger.Height()!=1{t.Fatal("retry did not apply finalized block")}
	if err:=store.ApplyFinalizedBlock(ledger,block,entry.Certificate,nil);err!=nil{t.Fatalf("exact finalized block retry not idempotent: %v",err)}
}

func TestApplyFinalizedBlockRejectsUncertifiedOrConflictingCanonicalBlocks(t *testing.T){
	cfg,keys,header:=finalityFixture(t)
	ledger,err:=core.NewLedgerForChain("finality-test",nil);if err!=nil{t.Fatal(err)}
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.AccountStateRoot,err=ledger.PreviewStateRoot(block);if err!=nil{t.Fatal(err)};block.Hash=block.CalculateHash()
	entry:=makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	entry.Certificate.Votes[0].Signature[0]^=0xff
	if err:=store.ApplyFinalizedBlock(ledger,block,entry.Certificate,nil);err==nil{t.Fatal("invalid commit certificate accepted")}
	if ledger.Height()!=0{t.Fatal("uncertified block changed canonical ledger")}
	if height,_:=store.Latest();height!=0{t.Fatal("invalid certificate changed finality archive")}
	conflict:=core.NewBlock(1,genesis.Hash,nil);conflict.Timestamp++;conflict.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;conflict.AccountStateRoot,err=ledger.PreviewStateRoot(conflict);if err!=nil{t.Fatal(err)};conflict.Hash=conflict.CalculateHash()
	if err:=ledger.ValidateBlock(conflict);err!=nil{t.Fatalf("conflict fixture invalid before apply: %v (height=%d prev=%s timestamp=%d basefee=%d verify=%v)",err,conflict.Height,conflict.PreviousHash,conflict.Timestamp,conflict.BaseFeePerUnit,conflict.VerifyHash())}
	if err:=ledger.ApplyBlock(conflict);err!=nil{t.Fatal(err)}
	validEntry:=makeFinalizedEntry(t,header,cfg.InitialValidatorSet,keys)
	if err:=store.ApplyFinalizedBlock(ledger,block,validEntry.Certificate,nil);!errors.Is(err,ErrFinalityConflict){t.Fatalf("conflicting canonical ledger accepted: %v",err)}
	if height,_:=store.Latest();height!=0{t.Fatal("conflicting ledger state polluted finality archive")}
}


func TestApplyFinalizedBlockDoesNotArchiveExecutionInvalidBlock(t *testing.T){
	cfg,keys,_:=finalityFixture(t)
	ledger,err:=core.NewLedgerForChain("finality-test",nil);if err!=nil{t.Fatal(err)}
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	invalid:=core.NewBlock(1,genesis.Hash,[]core.Transaction{{}})
	invalid.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit
	invalid.Hash=invalid.CalculateHash()
	entry:=makeFinalizedEntry(t,invalid.Header(),cfg.InitialValidatorSet,keys)
	store,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	if err:=store.ApplyFinalizedBlock(ledger,invalid,entry.Certificate,nil);err==nil{t.Fatal("execution-invalid block was finalized")}
	if ledger.Height()!=0{t.Fatal("execution-invalid block mutated ledger")}
	if height,_:=store.Latest();height!=0{t.Fatal("execution-invalid block polluted finality archive")}
}
