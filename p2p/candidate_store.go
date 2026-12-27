package p2p

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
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
type candidateRecord struct { ChainID string; Block core.Block }
type candidateEnvelope struct { Payload json.RawMessage; SHA256 string }

// CandidateStore stages bounded candidate blocks independently of canonical state.
// When opened with a path, every mutation is checksummed and fsynced before it is
// published in memory, so a validator can recover a candidate after a crash.
type CandidateStore struct {
	mu sync.RWMutex
	opts CandidateStoreOptions
	path string
	items map[candidateKey]stagedCandidate
	bytes int
}

func validateCandidateOptions(opts CandidateStoreOptions) error {
	if opts.MaxCandidates<=0 || opts.MaxBytes<=0 || opts.MaxBlockBytes<=0 || opts.MaxBlockBytes>opts.MaxBytes {
		return errors.New("invalid candidate store limits")
	}
	return nil
}
func NewCandidateStore(opts CandidateStoreOptions) (*CandidateStore,error) {
	if err:=validateCandidateOptions(opts);err!=nil{return nil,err}
	return &CandidateStore{opts:opts,items:make(map[candidateKey]stagedCandidate)},nil
}
func OpenCandidateStore(path string,opts CandidateStoreOptions)(*CandidateStore,error){
	if path=="" {return nil,errors.New("candidate store path is required")}
	s,err:=NewCandidateStore(opts);if err!=nil{return nil,err};s.path=path
	data,err:=os.ReadFile(path)
	if errors.Is(err,os.ErrNotExist){return s,nil};if err!=nil{return nil,err}
	dec:=json.NewDecoder(bytes.NewReader(data));dec.DisallowUnknownFields()
	var env candidateEnvelope
	if err=dec.Decode(&env);err!=nil{return nil,err}
	if err=dec.Decode(new(any));err!=io.EOF{return nil,ErrInvalidCandidate}
	sum:=sha256.Sum256(env.Payload);if env.SHA256!=hex.EncodeToString(sum[:]){return nil,ErrInvalidCandidate}
	pd:=json.NewDecoder(bytes.NewReader(env.Payload));pd.DisallowUnknownFields()
	var records []candidateRecord
	if err=pd.Decode(&records);err!=nil{return nil,err};if err=pd.Decode(new(any));err!=io.EOF{return nil,ErrInvalidCandidate}
	if len(records)>opts.MaxCandidates{return nil,ErrCandidateLimit}
	for _,record:=range records{
		block,size,cloneErr:=cloneCandidate(record.Block)
		if cloneErr!=nil||record.ChainID==""||block.Height==0||!block.VerifyHash()||size>opts.MaxBlockBytes{return nil,ErrInvalidCandidate}
		key:=candidateKey{chainID:record.ChainID,height:block.Height,hash:block.Hash}
		if _,exists:=s.items[key];exists{return nil,ErrInvalidCandidate}
		if s.bytes+size>opts.MaxBytes{return nil,ErrCandidateLimit}
		s.items[key]=stagedCandidate{block:block,encodedBytes:size};s.bytes+=size
	}
	return s,nil
}
func cloneCandidate(block core.Block) (core.Block,int,error) {
	data,err:=json.Marshal(block);if err!=nil{return core.Block{},0,err}
	var copy core.Block
	if err=json.Unmarshal(data,&copy);err!=nil{return core.Block{},0,err}
	return copy,len(data),nil
}
func (s *CandidateStore) persistLocked() error {
	if s.path=="" {return nil}
	records:=make([]candidateRecord,0,len(s.items))
	for key,item:=range s.items{records=append(records,candidateRecord{ChainID:key.chainID,Block:item.block})}
	sort.Slice(records,func(i,j int)bool{
		if records[i].ChainID!=records[j].ChainID{return records[i].ChainID<records[j].ChainID}
		if records[i].Block.Height!=records[j].Block.Height{return records[i].Block.Height<records[j].Block.Height}
		return records[i].Block.Hash<records[j].Block.Hash
	})
	payload,err:=json.Marshal(records);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	data,err:=json.Marshal(candidateEnvelope{Payload:payload,SHA256:hex.EncodeToString(sum[:])});if err!=nil{return err}
	dir:=filepath.Dir(s.path);if err=os.MkdirAll(dir,0700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dir,".genesis-candidates-*");if err!=nil{return err}
	name:=tmp.Name();defer os.Remove(name)
	if err=tmp.Chmod(0600);err!=nil{_ = tmp.Close();return err}
	if _,err=tmp.Write(data);err!=nil{_ = tmp.Close();return err}
	if err=tmp.Sync();err!=nil{_ = tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	if err=os.Rename(name,s.path);err!=nil{return err}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close();return d.Sync()
}
func (s *CandidateStore) Add(chainID string,block core.Block,validate func(core.Block)error) error {
	if s==nil||chainID==""||block.Height==0||!block.VerifyHash()||validate==nil{return ErrInvalidCandidate}
	copyBlock,size,err:=cloneCandidate(block);if err!=nil{return err}
	if size>s.opts.MaxBlockBytes{return ErrCandidateLimit}
	if err=validate(copyBlock);err!=nil{return err}
	key:=candidateKey{chainID:chainID,height:block.Height,hash:block.Hash}
	s.mu.Lock();defer s.mu.Unlock()
	if existing,ok:=s.items[key];ok{
		old,_,cloneErr:=cloneCandidate(existing.block)
		if cloneErr!=nil||!bytes.Equal(mustJSON(old),mustJSON(copyBlock)){return ErrInvalidCandidate}
		return nil
	}
	if len(s.items)>=s.opts.MaxCandidates||s.bytes+size>s.opts.MaxBytes{return ErrCandidateLimit}
	s.items[key]=stagedCandidate{block:copyBlock,encodedBytes:size};s.bytes+=size
	if err=s.persistLocked();err!=nil{delete(s.items,key);s.bytes-=size;return err}
	return nil
}
func (s *CandidateStore) Get(chainID string,height uint64,hash string)(core.Block,error){
	if s==nil{return core.Block{},ErrCandidateNotFound}
	s.mu.RLock();item,ok:=s.items[candidateKey{chainID:chainID,height:height,hash:hash}];s.mu.RUnlock()
	if !ok{return core.Block{},ErrCandidateNotFound}
	copyBlock,_,err:=cloneCandidate(item.block);return copyBlock,err
}
func (s *CandidateStore) Remove(chainID string,height uint64,hash string) bool {
	if s==nil{return false}
	key:=candidateKey{chainID:chainID,height:height,hash:hash}
	s.mu.Lock();defer s.mu.Unlock()
	item,ok:=s.items[key];if !ok{return false}
	delete(s.items,key);s.bytes-=item.encodedBytes
	if err:=s.persistLocked();err!=nil{s.items[key]=item;s.bytes+=item.encodedBytes;return false}
	return true
}
func (s *CandidateStore) Len()int{if s==nil{return 0};s.mu.RLock();defer s.mu.RUnlock();return len(s.items)}
func (s *CandidateStore) Bytes()int{if s==nil{return 0};s.mu.RLock();defer s.mu.RUnlock();return s.bytes}

type Candidate struct { ChainID string; Block core.Block }

// List returns defensive copies of every staged candidate for startup recovery.
func (s *CandidateStore) List() []Candidate {
	if s==nil{return nil}
	s.mu.RLock()
	out:=make([]Candidate,0,len(s.items))
	for key,item:=range s.items{
		block,_,err:=cloneCandidate(item.block)
		if err==nil{out=append(out,Candidate{ChainID:key.chainID,Block:block})}
	}
	s.mu.RUnlock()
	sort.Slice(out,func(i,j int)bool{
		if out[i].ChainID!=out[j].ChainID{return out[i].ChainID<out[j].ChainID}
		if out[i].Block.Height!=out[j].Block.Height{return out[i].Block.Height<out[j].Block.Height}
		return out[i].Block.Hash<out[j].Block.Hash
	})
	return out
}
