package p2p

import (
	"testing"
	"path/filepath"

	"github.com/mahehasan69/genesis-core/core"
)

func TestCandidateStoreStagesWithoutMutatingInputAndBoundsCapacity(t *testing.T) {
	opts:=CandidateStoreOptions{MaxCandidates:1,MaxBytes:1<<20,MaxBlockBytes:1<<19}
	store,err:=NewCandidateStore(opts);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,"parent",nil)
	if err=store.Add("chain",block,func(got core.Block)error{if got.Hash!=block.Hash{t.Fatal("validator received changed block")};return nil});err!=nil{t.Fatal(err)}
	if store.Len()!=1{t.Fatalf("expected one staged candidate, got %d",store.Len())}
	got,err:=store.Get("chain",1,block.Hash);if err!=nil{t.Fatal(err)}
	got.Timestamp++
	again,err:=store.Get("chain",1,block.Hash);if err!=nil{t.Fatal(err)}
	if again.Timestamp==got.Timestamp{t.Fatal("Get returned mutable internal candidate data")}
	other:=core.NewBlock(2,block.Hash,nil)
	if err=store.Add("chain",other,func(core.Block)error{return nil});err!=ErrCandidateLimit{t.Fatalf("expected bounded capacity error, got %v",err)}
	if !store.Remove("chain",1,block.Hash)||store.Len()!=0||store.Bytes()!=0{t.Fatal("candidate removal did not release capacity")}
}

func TestCandidateStoreRejectsInvalidCandidateAndValidationFailure(t *testing.T) {
	store,err:=NewCandidateStore(DefaultCandidateStoreOptions());if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,"parent",nil)
	if err=store.Add("chain",block,func(core.Block)error{return core.ErrInvalidBlock});err==nil{t.Fatal("accepted candidate rejected by deterministic validation")}
	block.Hash="bad"
	if err=store.Add("chain",block,func(core.Block)error{return nil});err!=ErrInvalidCandidate{t.Fatalf("expected invalid candidate error, got %v",err)}
	if store.Len()!=0{t.Fatal("invalid candidate was staged")}
}

func TestPersistentCandidateStoreRecoversCandidateAfterRestart(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"candidates.json")
	opts:=CandidateStoreOptions{MaxCandidates:4,MaxBytes:1<<20,MaxBlockBytes:1<<19}
	store,err:=OpenCandidateStore(path,opts);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,"parent",nil)
	if err=store.Add("persistent-chain",block,func(core.Block)error{return nil});err!=nil{t.Fatal(err)}
	reopened,err:=OpenCandidateStore(path,opts);if err!=nil{t.Fatal(err)}
	got,err:=reopened.Get("persistent-chain",1,block.Hash);if err!=nil{t.Fatal(err)}
	if got.Hash!=block.Hash||reopened.Len()!=1{t.Fatal("candidate was not recovered exactly")}
	if !reopened.Remove("persistent-chain",1,block.Hash){t.Fatal("failed to persist candidate removal")}
	again,err:=OpenCandidateStore(path,opts);if err!=nil{t.Fatal(err)}
	if again.Len()!=0{t.Fatal("removed candidate reappeared after restart")}
}
