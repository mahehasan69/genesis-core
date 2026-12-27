package p2p

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/mahehasan69/genesis-core/core"
)

var (
	ErrCandidateLimit = errors.New("candidate staging capacity exceeded")
	ErrInvalidCandidate = errors.New("invalid candidate block")
	ErrCandidateNotFound = errors.New("candidate block not found")
)

type CandidateStoreOptions struct { MaxCandidates int; MaxBytes int; MaxBlockBytes int }

func DefaultCandidateStoreOptions() CandidateStoreOptions {
	return CandidateStoreOptions{MaxCandidates:64,MaxBytes:16<<20,MaxBlockBytes:maxFrameBytes-(64<<10)}
}

type candidateKey struct { chainID string; height uint64; hash string }
type stagedCandidate struct { block core.Block; encodedBytes int }

// CandidateStore is bounded, in-memory staging. It deliberately has no API
// that applies a candidate to canonical state; callers must commit only after
// independently verifying finality.
type CandidateStore struct { mu sync.RWMutex; opts CandidateStoreOptions; items map[candidateKey]stagedCandidate; bytes int }

func NewCandidateStore(opts CandidateStoreOptions) (*CandidateStore,error) {
	if opts.MaxCandidates<=0 || opts.MaxBytes<=0 || opts.MaxBlockBytes<=0 || opts.MaxBlockBytes>opts.MaxBytes {
		return nil,errors.New("invalid candidate store limits")
	}
	return &CandidateStore{opts:opts,items:make(map[candidateKey]stagedCandidate)},nil
}

func cloneCandidate(block core.Block) (core.Block,int,error) {
	data,err:=json.Marshal(block);if err!=nil{return core.Block{},0,err}
	var copy core.Block
	if err=json.Unmarshal(data,&copy);err!=nil{return core.Block{},0,err}
	return copy,len(data),nil
}

// Add validates the block hash and caller-supplied deterministic execution
// checks before storing a defensive copy. Re-adding the same candidate is
// idempotent; a conflicting body under the same hash is rejected.
func (s *CandidateStore) Add(chainID string,block core.Block,validate func(core.Block)error) error {
	if s==nil || chainID=="" || block.Height==0 || !block.VerifyHash() || validate==nil {return ErrInvalidCandidate}
	copyBlock,size,err:=cloneCandidate(block);if err!=nil{return err}
	if size>s.opts.MaxBlockBytes{return ErrCandidateLimit}
	if err=validate(copyBlock);err!=nil{return err}
	key:=candidateKey{chainID:chainID,height:block.Height,hash:block.Hash}
	s.mu.Lock();defer s.mu.Unlock()
	if existing,ok:=s.items[key];ok {
		old,_,cloneErr:=cloneCandidate(existing.block)
		if cloneErr!=nil || string(mustJSON(old))!=string(mustJSON(copyBlock)){return ErrInvalidCandidate}
		return nil
	}
	if len(s.items)>=s.opts.MaxCandidates || s.bytes+size>s.opts.MaxBytes{return ErrCandidateLimit}
	s.items[key]=stagedCandidate{block:copyBlock,encodedBytes:size}
	s.bytes+=size
	return nil
}

func (s *CandidateStore) Get(chainID string,height uint64,hash string)(core.Block,error) {
	if s==nil{return core.Block{},ErrCandidateNotFound}
	s.mu.RLock();item,ok:=s.items[candidateKey{chainID:chainID,height:height,hash:hash}];s.mu.RUnlock()
	if !ok{return core.Block{},ErrCandidateNotFound}
	copyBlock,_,err:=cloneCandidate(item.block)
	return copyBlock,err
}

func (s *CandidateStore) Remove(chainID string,height uint64,hash string) bool {
	if s==nil{return false}
	key:=candidateKey{chainID:chainID,height:height,hash:hash}
	s.mu.Lock();defer s.mu.Unlock()
	item,ok:=s.items[key];if !ok{return false}
	delete(s.items,key);s.bytes-=item.encodedBytes
	return true
}

func (s *CandidateStore) Len() int {if s==nil{return 0};s.mu.RLock();defer s.mu.RUnlock();return len(s.items)}
func (s *CandidateStore) Bytes() int {if s==nil{return 0};s.mu.RLock();defer s.mu.RUnlock();return s.bytes}
