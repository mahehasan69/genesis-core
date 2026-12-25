package storage

import (
	"errors"
	"github.com/mahehasan69/genesis-core/core"
)

var ErrDifferentGenesis = errors.New("chains do not share the same genesis block")

// ForkReport describes two validated histories without choosing a winner.
type ForkReport struct {
	HasFork bool
	CommonAncestorHeight uint64
	DivergenceHeight uint64
	LocalTipHeight uint64
	LocalTipHash string
	RemoteTipHeight uint64
	RemoteTipHash string
}

// AnalyzeFork validates both histories and identifies their common prefix.
// It never rewrites storage or selects a canonical chain.
func AnalyzeFork(local,remote []core.Block)(ForkReport,error){
	if len(local)==0||len(remote)==0{return ForkReport{},ErrEmptyChain}
	if err:=validateHistory(local);err!=nil{return ForkReport{},err}
	if err:=validateHistory(remote);err!=nil{return ForkReport{},err}
	if local[0].Hash!=remote[0].Hash{return ForkReport{},ErrDifferentGenesis}
	r:=ForkReport{LocalTipHeight:local[len(local)-1].Height,LocalTipHash:local[len(local)-1].Hash,RemoteTipHeight:remote[len(remote)-1].Height,RemoteTipHash:remote[len(remote)-1].Hash}
	limit:=len(local);if len(remote)<limit{limit=len(remote)}
	for i:=0;i<limit;i++{
		if local[i].Hash!=remote[i].Hash{r.HasFork=true;r.DivergenceHeight=local[i].Height;r.CommonAncestorHeight=local[i].Height-1;return r,nil}
		r.CommonAncestorHeight=local[i].Height
	}
	return r,nil
}
func validateHistory(blocks []core.Block)error{
	if err:=validateGenesis(blocks[0]);err!=nil{return err}
	for i:=1;i<len(blocks);i++{
		prev,b:=blocks[i-1],blocks[i]
		if b.Height!=prev.Height+1||b.PreviousHash!=prev.Hash||!b.VerifyHash(){return ErrBrokenChain}
		for _,tx:=range b.Transactions{if err:=tx.Verify();err!=nil{return ErrCorruptRecord}}
	}
	return nil
}
