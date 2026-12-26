package finality

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/lightclient"
)

var (
	ErrInvalidConfig = errors.New("invalid finality store configuration")
	ErrInvalidState = errors.New("invalid finality store state")
	ErrFinalityConflict = errors.New("conflicting finalized block at an existing height")
	ErrFinalityGap = errors.New("finality entry is not the next sequential height")
	ErrLedgerAheadOfFinality = errors.New("canonical ledger is ahead of the finalized block")
)

const storeVersion = 1
const maxStoreBytes = 64 << 20

type Config struct {
	Path string
	ChainID string
	TrustedHeight uint64
	TrustedHash string
	InitialValidatorSet *consensus.ValidatorSet
}

type state struct {
	Version int
	ChainID string
	TrustedHeight uint64
	TrustedHash string
	Entries []lightclient.FinalizedHeader
}

type envelope struct {
	Payload json.RawMessage
	SHA256 string
}

// Store archives quorum-certified headers and refuses to replace a finalized
// block at an already-used height. It is a local single-process archive.
type Store struct {
	mu sync.Mutex
	cfg Config
	entries []lightclient.FinalizedHeader
	latestHeight uint64
	latestHash string
}

func Open(cfg Config) (*Store,error) {
	if cfg.Path=="" || cfg.ChainID=="" || cfg.InitialValidatorSet==nil || len(cfg.TrustedHash)!=64 {
		return nil,ErrInvalidConfig
	}
	raw,err:=hex.DecodeString(cfg.TrustedHash)
	if err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=cfg.TrustedHash { return nil,ErrInvalidConfig }
	s:=&Store{cfg:cfg,latestHeight:cfg.TrustedHeight,latestHash:cfg.TrustedHash}
	data,err:=os.ReadFile(cfg.Path)
	if errors.Is(err,os.ErrNotExist) {
		if err=s.persist(nil);err!=nil{return nil,err}
		return s,nil
	}
	if err!=nil{return nil,err}
	if len(data)>maxStoreBytes{return nil,ErrInvalidState}
	dec:=json.NewDecoder(bytes.NewReader(data));dec.DisallowUnknownFields()
	var env envelope
	if err=dec.Decode(&env);err!=nil{return nil,fmt.Errorf("%w: %v",ErrInvalidState,err)}
	if err=dec.Decode(new(any));err!=io.EOF{return nil,ErrInvalidState}
	sum:=sha256.Sum256(env.Payload)
	if env.SHA256!=hex.EncodeToString(sum[:]){return nil,ErrInvalidState}
	pd:=json.NewDecoder(bytes.NewReader(env.Payload));pd.DisallowUnknownFields()
	var st state
	if err=pd.Decode(&st);err!=nil{return nil,fmt.Errorf("%w: %v",ErrInvalidState,err)}
	if err=pd.Decode(new(any));err!=io.EOF{return nil,ErrInvalidState}
	if st.Version!=storeVersion || st.ChainID!=cfg.ChainID || st.TrustedHeight!=cfg.TrustedHeight || st.TrustedHash!=cfg.TrustedHash {
		return nil,ErrInvalidState
	}
	if len(st.Entries)>0 {
		if err=lightclient.VerifyFinalizedHeaderChainWithTransitions(st.Entries,cfg.TrustedHeight,cfg.TrustedHash,cfg.ChainID,cfg.InitialValidatorSet);err!=nil{return nil,fmt.Errorf("%w: %v",ErrInvalidState,err)}
		s.entries=cloneEntries(st.Entries)
		last:=s.entries[len(s.entries)-1].Header
		s.latestHeight,s.latestHash=last.Height,last.Hash
	}
	return s,nil
}

func cloneEntries(entries []lightclient.FinalizedHeader) []lightclient.FinalizedHeader {
	out:=make([]lightclient.FinalizedHeader,len(entries))
	for i,entry:=range entries {
		data,_:=json.Marshal(entry)
		_ = json.Unmarshal(data,&out[i])
	}
	return out
}

func (s *Store) persist(entries []lightclient.FinalizedHeader) error {
	st:=state{Version:storeVersion,ChainID:s.cfg.ChainID,TrustedHeight:s.cfg.TrustedHeight,TrustedHash:s.cfg.TrustedHash,Entries:entries}
	payload,err:=json.Marshal(st);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	data,err:=json.Marshal(envelope{Payload:payload,SHA256:hex.EncodeToString(sum[:])});if err!=nil{return err}
	dir:=filepath.Dir(s.cfg.Path)
	if err=os.MkdirAll(dir,0700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dir,".genesis-finality-*");if err!=nil{return err}
	name:=tmp.Name();defer os.Remove(name)
	if err=tmp.Chmod(0600);err!=nil{_ = tmp.Close();return err}
	if _,err=tmp.Write(data);err!=nil{_ = tmp.Close();return err}
	if err=tmp.Sync();err!=nil{_ = tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	if err=os.Rename(name,s.cfg.Path);err!=nil{return err}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close()
	return d.Sync()
}

// Append persists a verified finalized header before publishing it in memory.
// Exact retries are idempotent; a different block at the same height is fatal.
func (s *Store) Append(entry lightclient.FinalizedHeader) error {
	s.mu.Lock();defer s.mu.Unlock()
	height:=entry.Header.Height
	if height<=s.latestHeight {
		if height>s.cfg.TrustedHeight {
			existing:=s.entries[height-s.cfg.TrustedHeight-1]
			oldDigest,oldErr:=lightclient.Digest([]lightclient.FinalizedHeader{existing})
			newDigest,newErr:=lightclient.Digest([]lightclient.FinalizedHeader{entry})
			if oldErr==nil && newErr==nil && existing.Header.Hash==entry.Header.Hash && oldDigest==newDigest{return nil}
		}
		return ErrFinalityConflict
	}
	if s.latestHeight==^uint64(0) || height!=s.latestHeight+1{return ErrFinalityGap}
	candidate:=append(cloneEntries(s.entries),cloneEntries([]lightclient.FinalizedHeader{entry})[0])
	if err:=lightclient.VerifyFinalizedHeaderChainWithTransitions(candidate,s.cfg.TrustedHeight,s.cfg.TrustedHash,s.cfg.ChainID,s.cfg.InitialValidatorSet);err!=nil{return fmt.Errorf("%w: %v",ErrInvalidState,err)}
	if err:=s.persist(candidate);err!=nil{return err}
	s.entries=candidate
	s.latestHeight=entry.Header.Height
	s.latestHash=entry.Header.Hash
	return nil
}

func (s *Store) Latest() (uint64,string) {
	s.mu.Lock();defer s.mu.Unlock()
	return s.latestHeight,s.latestHash
}

func (s *Store) Entry(height uint64) (lightclient.FinalizedHeader,error) {
	s.mu.Lock();defer s.mu.Unlock()
	if height<=s.cfg.TrustedHeight || height>s.latestHeight{return lightclient.FinalizedHeader{},os.ErrNotExist}
	return cloneEntries([]lightclient.FinalizedHeader{s.entries[height-s.cfg.TrustedHeight-1]})[0],nil
}

func (s *Store) Entries(from,to uint64) ([]lightclient.FinalizedHeader,error) {
	s.mu.Lock();defer s.mu.Unlock()
	if from<=s.cfg.TrustedHeight || to<from || to>s.latestHeight || to-from>=1000{return nil,ErrInvalidConfig}
	return cloneEntries(s.entries[from-s.cfg.TrustedHeight-1:to-s.cfg.TrustedHeight]),nil
}


// ApplyFinalizedBlock is the finality-first canonical application path. It
// verifies and archives the certificate before applying the block to the
// ledger. If the process crashes after archive persistence, retrying this
// method safely completes the ledger application.
func (s *Store) ApplyFinalizedBlock(ledger core.LedgerStore, block core.Block, certificate consensus.CommitCertificate, transition *consensus.ValidatorSetTransition) error {
	if ledger==nil || block.Height==0 || !block.VerifyHash() { return ErrInvalidState }
	height:=ledger.Height()
	if height>block.Height { return ErrLedgerAheadOfFinality }
	if height==block.Height {
		existing,err:=ledger.BlockByHeight(height)
		if err!=nil{return err}
		if existing.Hash!=block.Hash{return ErrFinalityConflict}
	} else {
		if height==^uint64(0) || height+1!=block.Height{return ErrFinalityGap}
		tip,err:=ledger.BlockByHeight(height)
		if err!=nil{return err}
		if tip.Hash!=block.PreviousHash{return ErrFinalityConflict}
		if err:=ledger.ValidateBlock(block);err!=nil{return fmt.Errorf("%w: block execution validation failed: %v",ErrInvalidState,err)}
	}
	entry:=lightclient.FinalizedHeader{Header:block.Header(),Certificate:certificate,Transition:transition}
	if err:=s.Append(entry);err!=nil{return err}
	if height==block.Height{return nil}
	return ledger.ApplyBlock(block)
}
