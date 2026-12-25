package storage

import (
	"errors"
	"testing"
	"github.com/mahehasan69/genesis-core/core"
)

func forkHistories()([]core.Block,[]core.Block){
	g:=core.NewBlock(0,"",nil)
	c:=core.Block{Height:1,PreviousHash:g.Hash,Timestamp:g.Timestamp+1};c.Hash=c.CalculateHash()
	a:=core.Block{Height:2,PreviousHash:c.Hash,Timestamp:c.Timestamp+1};a.Hash=a.CalculateHash()
	b:=core.Block{Height:2,PreviousHash:c.Hash,Timestamp:c.Timestamp+2};b.Hash=b.CalculateHash()
	return []core.Block{g,c,a},[]core.Block{g,c,b}
}
func TestAnalyzeForkFindsCommonAncestor(t *testing.T){
	a,b:=forkHistories();r,err:=AnalyzeFork(a,b);if err!=nil{t.Fatal(err)}
	if !r.HasFork||r.CommonAncestorHeight!=1||r.DivergenceHeight!=2{t.Fatalf("unexpected report: %+v",r)}
}
func TestAnalyzeForkRecognizesPrefix(t *testing.T){
	a,_:=forkHistories();r,err:=AnalyzeFork(a,a[:2]);if err!=nil{t.Fatal(err)}
	if r.HasFork||r.CommonAncestorHeight!=1{t.Fatalf("expected common prefix: %+v",r)}
}
func TestAnalyzeForkRejectsDifferentGenesis(t *testing.T){
	a,b:=forkHistories();b[0].Timestamp++;b[0].Hash=b[0].CalculateHash();b[1].PreviousHash=b[0].Hash;b[1].Hash=b[1].CalculateHash();b[2].PreviousHash=b[1].Hash;b[2].Hash=b[2].CalculateHash()
	if _,err:=AnalyzeFork(a,b);!errors.Is(err,ErrDifferentGenesis){t.Fatalf("got %v",err)}
}
func TestAnalyzeForkRejectsBrokenHistory(t *testing.T){
	a,b:=forkHistories();b[2].PreviousHash="invalid"
	if _,err:=AnalyzeFork(a,b);!errors.Is(err,ErrBrokenChain){t.Fatalf("got %v",err)}
}
