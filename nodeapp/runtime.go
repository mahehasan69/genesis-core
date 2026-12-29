package nodeapp

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
	"github.com/mahehasan69/genesis-core/mempool"
	"github.com/mahehasan69/genesis-core/p2p"
)

type Runtime struct {
	Config Config
	Node *p2p.Node
	Service *p2p.Service
	Driver *consensus.Driver
	Ledger *core.BoltLedger
	ValidatorSet *consensus.ValidatorSet
	NextValidatorSet *consensus.ValidatorSet
	ValidatorHistory *consensus.ValidatorSetHistory
	Pool *mempool.Pool
	Economics *economics.Store
	ProducerPublicKey []byte
	Candidates *p2p.CandidateStore
	API *APIServer
	finalityDir string
	safetyHaltPath string
	safetyHaltMu sync.Mutex
	safetyHalt *SafetyHaltRecord
	commitMu sync.Mutex
	proposeMu sync.Mutex
	closeOnce sync.Once
	closeErr error
	cancel context.CancelFunc
	maintenance sync.WaitGroup
	consensusRoundTimeout time.Duration
}

var (
	ErrInsecureNodeKey = errors.New("node.key must be a regular file accessible only by its owner")
	ErrSafetyHalted = errors.New("runtime halted after conflicting certified finality")
	ErrInvalidSafetyHaltRecord = errors.New("invalid persisted safety halt record")
)

func readNodeKey(path string) (ed25519.PrivateKey,error) {
	info,err:=os.Lstat(path)
	if err!=nil{return nil,err}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 { return nil,ErrInsecureNodeKey }
	raw,err:=os.ReadFile(path);if err!=nil{return nil,err}
	decoded,err:=hex.DecodeString(string(raw));if err!=nil || len(decoded)!=ed25519.PrivateKeySize{return nil,errors.New("node.key must contain a hex-encoded Ed25519 private key")}
	return ed25519.PrivateKey(decoded),nil
}

func Open(cfg Config) (*Runtime,error) {
	expectedGenesis,genesisErr:=calculateConfigGenesisHash(cfg)
	if genesisErr!=nil||cfg.GenesisHash==""||cfg.GenesisHash!=expectedGenesis{return nil,ErrInvalidConfig}
	if cfg.ChainID=="" || cfg.GenesisHash=="" || cfg.DataDir=="" {return nil,ErrInvalidConfig}
	if cfg.ValidatorEnabled && cfg.DevMode {return nil,ErrInvalidConfig}
	validatorSet,validatorErr:=cfg.InitialValidatorSet()
	if validatorErr!=nil{return nil,ErrInvalidConfig}
	key,err:=readNodeKey(filepath.Join(cfg.DataDir,"node.key"));if err!=nil{return nil,err}
	if cfg.ValidatorEnabled && validatorSet==nil{return nil,consensus.ErrNotValidator}
	economicPolicy:=cfg.EconomicPolicy
	if economicPolicy.MaxValidators==0{economicPolicy=economics.NoIssuancePolicy()}
	initialValidators:=make([]core.GenesisValidator,0)
	if validatorSet!=nil{for _,validator:=range validatorSet.Validators(){initialValidators=append(initialValidators,core.GenesisValidator{PublicKey:append([]byte(nil),validator.PublicKey...),Power:validator.Power})}}
	ledger,err:=core.OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(filepath.Join(cfg.DataDir,"ledger.db"),cfg.ChainID,cfg.GenesisHash,cfg.GenesisAllocations,economicPolicy,initialValidators);if err!=nil{return nil,err}
	failLedger:=func(e error)(*Runtime,error){_ = ledger.Close();return nil,e}
	economicStore,err:=economics.OpenStoreWithPolicy(filepath.Join(cfg.DataDir,"economics.json"),economicPolicy);if err!=nil{return failLedger(err)}
	feePolicy:=core.DefaultFeePolicy()
	pool,err:=mempool.Open(filepath.Join(cfg.DataDir,"mempool.json"),cfg.PoolCapacity,func(tx core.Transaction)error{
		if (tx.Version!=core.TransactionVersionChainBound&&tx.Version!=core.TransactionVersionEconomic&&tx.Version!=core.TransactionVersionGovernance&&tx.Version!=core.TransactionVersionEvidence)||tx.ChainID!=cfg.ChainID{return core.ErrTransactionChainMismatch}
		return feePolicy.Validate(tx)
	});if err!=nil{return failLedger(err)}
	node,err:=p2p.NewNodeWithGenesis(cfg.ChainID,cfg.GenesisHash,key,nil);if err!=nil{return failLedger(err)}
	candidates,err:=p2p.OpenCandidateStore(filepath.Join(cfg.DataDir,"consensus","candidates.json"),p2p.DefaultCandidateStoreOptions())
	if err!=nil{_ = node.Close();return failLedger(err)}
	roundTimeout:=5*time.Second
	if cfg.RoundTimeoutMS>0{roundTimeout=time.Duration(cfg.RoundTimeoutMS)*time.Millisecond}
	runtime:=&Runtime{Config:cfg,Node:node,Ledger:ledger,Pool:pool,Economics:economicStore,ValidatorSet:validatorSet,Candidates:candidates,ProducerPublicKey:append([]byte(nil),key.Public().(ed25519.PublicKey)...),finalityDir:filepath.Join(cfg.DataDir,"finality"),safetyHaltPath:filepath.Join(cfg.DataDir,"safety-halt.json"),consensusRoundTimeout:roundTimeout}
	if err=runtime.loadSafetyHalt();err!=nil{_ = node.Close();return failLedger(err)}
	if validatorSet != nil {
		history, historyErr := consensus.OpenValidatorSetHistory(filepath.Join(cfg.DataDir, "consensus", "validator-sets.json"), cfg.ChainID, validatorSet)
		if historyErr != nil { _ = node.Close(); return failLedger(historyErr) }
		runtime.ValidatorHistory = history
	}
	if err=runtime.recoverFinality();err!=nil{if runtime.ValidatorHistory != nil { _ = runtime.ValidatorHistory.Close() }; _ = node.Close();return failLedger(err)}
	if err=runtime.refreshNextValidatorSet();err!=nil{if runtime.ValidatorHistory != nil { _ = runtime.ValidatorHistory.Close() }; _ = node.Close();return failLedger(err)}
	// Use the history-authenticated set for the next uncommitted height after recovery.
	if runtime.NextValidatorSet != nil { runtime.ValidatorSet = runtime.NextValidatorSet; validatorSet = runtime.NextValidatorSet }
	if cfg.ValidatorEnabled {
		if validatorSet == nil { _ = node.Close(); return failLedger(consensus.ErrNotValidator) }
		if _, ok := validatorSet.Validator(key.Public().(ed25519.PublicKey)); !ok {
			_ = node.Close()
			return failLedger(consensus.ErrNotValidator)
		}
		consensusDir:=filepath.Join(cfg.DataDir,"consensus")
		if err=os.MkdirAll(consensusDir,0700);err!=nil{_ = node.Close();return failLedger(err)}
		height:=ledger.Height()+1
		enginePath:=filepath.Join(consensusDir,fmt.Sprintf("engine-%020d.json",height))
		signerPath:=filepath.Join(consensusDir,"signer-"+hex.EncodeToString(key.Public().(ed25519.PublicKey))+".jsonl")
		driver,driverErr:=consensus.OpenDriverForHeight(consensus.DriverConfig{
			ChainID:cfg.ChainID,Height:height,ValidatorSet:validatorSet,PrivateKey:key,
			EnginePath:enginePath,SignerJournalPath:signerPath,
			ValidateBlock:func(hash string)error{
				block,getErr:=candidates.Get(cfg.ChainID,height,hash);if getErr!=nil{return getErr}
				if block.Height!=height||block.Hash!=hash{return consensus.ErrInvalidProposal}
				return ledger.ValidateBlock(block)
			},
		}, runtime.ValidatorHistory)
		if driverErr!=nil{_ = node.Close();return failLedger(driverErr)}
		runtime.Driver=driver
		service,serviceErr:=p2p.NewValidatorService(p2p.ValidatorServiceConfig{
			Node:node,Pool:pool,Driver:driver,Validators:validatorSet,
			Ledger:ledger,RequireCertifiedSync:true,ApplyCertifiedBatch:runtime.applyCertifiedBatch,SyncAnchor:runtime.syncAnchor,LoadCommitCertificate:runtime.loadCommitCertificate,
			AcceptCandidate:func(block core.Block)error{
				if block.Height!=ledger.Height()+1{return p2p.ErrInvalidCandidate}
				return candidates.Add(cfg.ChainID,block,ledger.ValidateBlock)
			},
			OnConsensusCommit:func(action consensus.Action)error{
				certificate,certErr:=driver.CommitCertificate();if certErr!=nil{return certErr}
				if certificate.Height!=action.Height||certificate.BlockHash!=action.BlockHash{return consensus.ErrInvalidCommitCertificate}
				return runtime.commitCertifiedBlock(certificate)
			},
			ProcessCommitCertificate:func(certificate consensus.CommitCertificate)error{return runtime.commitCertifiedBlock(certificate)},
			ValidatorSetForHeight:runtime.validatorSetForHeight,
			ProcessValidatorSetTransition:func(next *consensus.ValidatorSet, header core.BlockHeader, certificate consensus.CommitCertificate, transition consensus.ValidatorSetTransition) error {
				if runtime.ValidatorHistory == nil || next == nil { return consensus.ErrInvalidValidatorSetTransition }
				if err := runtime.ValidatorHistory.Append(consensus.ValidatorSetHistoryRecord{Header:header, Certificate:certificate, Transition:transition}); err != nil { return err }
				return runtime.refreshNextValidatorSet()
			},
			LoadValidatorTransitions:func(fromHeaderHeight uint64, limit int) ([]p2p.ValidatorSetTransitionRecord,error) {
				if runtime.ValidatorHistory == nil { return nil, consensus.ErrValidatorSetHistory }
				records, historyErr := runtime.ValidatorHistory.RecordsFrom(fromHeaderHeight, limit)
				if historyErr != nil { return nil, historyErr }
				out := make([]p2p.ValidatorSetTransitionRecord, len(records))
				for i, record := range records { out[i] = p2p.ValidatorSetTransitionRecord{Header:record.Header, Certificate:record.Certificate, Transition:record.Transition} }
				return out, nil
			},
			LoadValidatorSetState:func() (*consensus.ValidatorSet,uint64,error) {
				if runtime.ValidatorHistory == nil { return nil,0,consensus.ErrValidatorSetHistory }
				active, historyErr := runtime.ValidatorHistory.SetForHeight(ledger.Height()+1)
				if historyErr != nil { return nil,0,historyErr }
				return active,runtime.ValidatorHistory.LastTransitionHeight(),nil
			},
		})
		if serviceErr!=nil{_ = driver.Close();_ = node.Close();return failLedger(serviceErr)}
		runtime.Service=service
		if driver.Snapshot().CommittedHash!=""{
			certificate,certErr:=driver.CommitCertificate()
			if certErr!=nil{_ = driver.Close();_ = node.Close();return failLedger(certErr)}
			if certErr=runtime.commitCertifiedBlock(certificate);certErr!=nil{_ = driver.Close();_ = node.Close();return failLedger(certErr)}
		}
	} else {
		service,serviceErr:=p2p.NewService(p2p.ServiceConfig{
			Node:node,Pool:pool,Ledger:ledger,Validators:validatorSet,RequireCertifiedSync:true,ApplyCertifiedBatch:runtime.applyCertifiedBatch,SyncAnchor:runtime.syncAnchor,LoadCommitCertificate:runtime.loadCommitCertificate,
			ValidatorSetForHeight:runtime.validatorSetForHeight,
			AcceptCandidate:func(block core.Block)error{return candidates.Add(cfg.ChainID,block,ledger.ValidateBlock)},
			AcceptBlock:func(block core.Block)error{
				if err:=ledger.ApplyBlock(block);err!=nil{return err}
				return pool.RemoveIncluded(block)
			},
		})
		if serviceErr!=nil{_ = node.Close();return failLedger(serviceErr)}
		runtime.Service=service
	}
	return runtime,nil
}

// recoverFinality completes an interrupted certificate-first commit before a
// new validator driver is opened. A persisted certificate without its staged
// block is a hard startup failure, never permission to sign another height.
func (r *Runtime) recoverFinality() error {
	for _,candidate:=range r.Candidates.List(){
		if candidate.ChainID!=r.Config.ChainID{continue}
		if candidate.Block.Height<=r.Ledger.Height(){
			committed,err:=r.Ledger.BlockByHeight(candidate.Block.Height);if err!=nil{return err}
			if committed.Hash!=candidate.Block.Hash {
				if !_removeCandidate(r.Candidates,candidate) { return errors.New("could not durably remove stale candidate") }
			} else {
				if err=r.Pool.RemoveIncluded(committed);err!=nil{return err}
				if !_removeCandidate(r.Candidates,candidate){return errors.New("could not durably remove committed candidate")}
			}
		} else if candidate.Block.Height>r.Ledger.Height()+1 {
			if !_removeCandidate(r.Candidates,candidate){return errors.New("could not durably remove future candidate")}
		}
	}
	if r.ValidatorSet==nil{return nil}
	for {
		nextHeight:=r.Ledger.Height()+1
		certificate,err:=loadCommitCertificate(r.finalityDir,nextHeight)
		if errors.Is(err,os.ErrNotExist){return nil}
		if err!=nil{return err}
		if certificate.ChainID!=r.Config.ChainID||certificate.Verify(r.ValidatorSet)!=nil{return consensus.ErrInvalidCommitCertificate}
		if err=r.commitCertifiedBlock(certificate);err!=nil{return err}
	}
}

func _removeCandidate(store *p2p.CandidateStore,candidate p2p.Candidate)bool{
	return store.Remove(candidate.ChainID,candidate.Block.Height,candidate.Block.Hash)
}

// commitCertifiedBlock is the only validator-mode path that mutates canonical
// state. It archives the verified quorum certificate before applying the
// already-staged, execution-validated block; startup recovery completes a
// crash between those durable writes.
func (r *Runtime) validatorSetForHeight(height uint64) (*consensus.ValidatorSet,error) {
	if r.ValidatorHistory != nil { return r.ValidatorHistory.SetForHeight(height) }
	if r.ValidatorSet == nil || height == 0 { return nil, consensus.ErrUnknownValidator }
	return r.ValidatorSet, nil
}

// refreshNextValidatorSet selects the set scheduled for the next uncommitted
// height. A transition in block H therefore cannot affect H's certificate.
func (r *Runtime) refreshNextValidatorSet() error {
	if r.ValidatorSet == nil { r.NextValidatorSet = nil; return nil }
	set, err := r.validatorSetForHeight(r.Ledger.Height()+1)
	if err != nil { return err }
	r.NextValidatorSet = set
	return nil
}

// SafetyHaltRecord is durable evidence that two valid certified checkpoints
// conflict at a height already present in the local canonical ledger.
type SafetyHaltRecord struct {
	Height uint64 `json:"height"`
	LocalBlockHash string `json:"local_block_hash"`
	ConflictingBlockHash string `json:"conflicting_block_hash"`
	Reason string `json:"reason"`
	DetectedAt int64 `json:"detected_at"`
}

func (r *Runtime) loadSafetyHalt() error {
	raw,err:=os.ReadFile(r.safetyHaltPath)
	if errors.Is(err,os.ErrNotExist){return nil}
	if err!=nil{return err}
	var record SafetyHaltRecord
	if json.Unmarshal(raw,&record)!=nil || record.Height==0 || record.LocalBlockHash=="" || record.ConflictingBlockHash=="" || record.Reason=="" || record.DetectedAt<=0{return ErrInvalidSafetyHaltRecord}
	r.safetyHaltMu.Lock()
	r.safetyHalt=&record
	r.safetyHaltMu.Unlock()
	return nil
}

func (r *Runtime) persistSafetyHalt(record SafetyHaltRecord) error {
	data,err:=json.Marshal(record);if err!=nil{return err}
	dir:=filepath.Dir(r.safetyHaltPath)
	if err=os.MkdirAll(dir,0700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dir,".safety-halt-*");if err!=nil{return err}
	name:=tmp.Name();defer os.Remove(name)
	if err=tmp.Chmod(0600);err!=nil{_ = tmp.Close();return err}
	if _,err=tmp.Write(data);err!=nil{_ = tmp.Close();return err}
	if err=tmp.Sync();err!=nil{_ = tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	if err=os.Rename(name,r.safetyHaltPath);err!=nil{return err}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close()
	return d.Sync()
}

func (r *Runtime) recordSafetyHalt(height uint64,localHash,conflictingHash string) error {
	r.safetyHaltMu.Lock()
	if r.safetyHalt!=nil { r.safetyHaltMu.Unlock();return ErrSafetyHalted }
	record:=SafetyHaltRecord{Height:height,LocalBlockHash:localHash,ConflictingBlockHash:conflictingHash,Reason:"conflicting valid commit certificates",DetectedAt:time.Now().Unix()}
	r.safetyHalt=&record
	err:=r.persistSafetyHalt(record)
	r.safetyHaltMu.Unlock()
	if r.cancel!=nil{r.cancel()}
	if r.Node!=nil{go func(){_ = r.Node.Close()}()}
	if err!=nil{return errors.Join(ErrSafetyHalted,err)}
	return ErrSafetyHalted
}

func (r *Runtime) SafetyHalted() bool {
	r.safetyHaltMu.Lock()
	defer r.safetyHaltMu.Unlock()
	return r.safetyHalt!=nil
}

// syncAnchor exposes the next canonical height and parent hash to P2P.
func (r *Runtime) syncAnchor() (uint64,string,error) {
	height:=r.Ledger.Height()
	tip,err:=r.Ledger.BlockByHeight(height)
	if err!=nil{return 0,"",err}
	return height+1,tip.Hash,nil
}

// loadCommitCertificate prefers the atomic Bolt record and falls back to the
// legacy finality archive for blocks committed before certified storage existed.
func (r *Runtime) loadCommitCertificate(height uint64, blockHash string) (consensus.CommitCertificate,error) {
	if raw,storedHash,err:=r.Ledger.LoadCommitCertificate(height);err==nil {
		var certificate consensus.CommitCertificate
		if storedHash!=blockHash || json.Unmarshal(raw,&certificate)!=nil { return consensus.CommitCertificate{},consensus.ErrInvalidCommitCertificate }
		return certificate,nil
	}
	certificate,err:=loadCommitCertificate(r.finalityDir,height)
	if err!=nil{return consensus.CommitCertificate{},err}
	if certificate.BlockHash!=blockHash{return consensus.CommitCertificate{},consensus.ErrInvalidCommitCertificate}
	return certificate,nil
}

// applyCertifiedBatch verifies every certificate against the historical set,
// then delegates deterministic execution and the all-or-nothing write to Bolt.
func (r *Runtime) applyCertifiedBatch(batch []p2p.CertifiedBlock) error {
	if r.SafetyHalted(){return ErrSafetyHalted}
	if len(batch)==0 || len(batch)>100{return p2p.ErrInvalidPayload}
	r.commitMu.Lock()
	defer r.commitMu.Unlock()
	expected,parent,err:=r.syncAnchor()
	if err!=nil{return err}
	blocks:=make([]core.Block,len(batch))
	certificates:=make([][]byte,len(batch))
	for i,item:=range batch {
		block,certificate:=item.Block,item.Certificate
		if block.Height!=expected || block.PreviousHash!=parent || !block.VerifyHash() || certificate.Height!=block.Height || certificate.BlockHash!=block.Hash || certificate.ChainID!=r.Config.ChainID{return core.ErrInvalidBlock}
		set,setErr:=r.validatorSetForHeight(block.Height)
		if setErr!=nil || set==nil || certificate.Verify(set)!=nil{return consensus.ErrInvalidCommitCertificate}
		certificates[i],err=json.Marshal(certificate)
		if err!=nil{return err}
		blocks[i]=block
		expected++
		parent=block.Hash
	}
	if err=r.Ledger.ApplyCertifiedBlocks(blocks,certificates);err!=nil{return err}
	if err=r.refreshNextValidatorSet();err!=nil{return err}
	for _,block:=range blocks {
		if err=r.Pool.RemoveIncluded(block);err!=nil{return err}
		if staged,stagedErr:=r.Candidates.Get(r.Config.ChainID,block.Height,block.Hash);stagedErr==nil {
			if !_removeCandidate(r.Candidates,p2p.Candidate{ChainID:r.Config.ChainID,Block:staged}){return errors.New("could not durably remove synchronized candidate")}
		}
	}
	return nil
}

func (r *Runtime) commitCertifiedBlock(certificate consensus.CommitCertificate) error {
	r.commitMu.Lock()
	defer r.commitMu.Unlock()
	set, setErr := r.validatorSetForHeight(certificate.Height)
	if r.SafetyHalted(){return ErrSafetyHalted}
	if setErr != nil || set == nil || certificate.ChainID!=r.Config.ChainID||certificate.Verify(set)!=nil{return consensus.ErrInvalidCommitCertificate}
	height:=r.Ledger.Height()
	rawCertificate,marshalErr:=json.Marshal(certificate)
	if marshalErr!=nil{return marshalErr}
	if certificate.Height<=height {
		committed,err:=r.Ledger.BlockByHeight(certificate.Height);if err!=nil{return err}
		if committed.Hash!=certificate.BlockHash{return r.recordSafetyHalt(certificate.Height,committed.Hash,certificate.BlockHash)}
		if r.Driver!=nil && certificate.Height==height { if err=r.Driver.AcceptCommitCertificate(certificate);err!=nil{return err} }
		if err=r.Ledger.StoreCommitCertificate(certificate.Height,committed.Hash,rawCertificate);err!=nil{return err}
		if err=persistCommitCertificate(r.finalityDir,certificate);err!=nil{return err}
		if err=r.Pool.RemoveIncluded(committed);err!=nil{return err}
		if staged,stagedErr:=r.Candidates.Get(r.Config.ChainID,certificate.Height,certificate.BlockHash);stagedErr==nil {
			if !_removeCandidate(r.Candidates,p2p.Candidate{ChainID:r.Config.ChainID,Block:staged}){return errors.New("could not durably remove committed candidate")}
		}
		return nil
	}
	if certificate.Height!=height+1{return consensus.ErrCommitMismatch}
	block,err:=r.Candidates.Get(r.Config.ChainID,certificate.Height,certificate.BlockHash);if err!=nil{return err}
	tip,err:=r.Ledger.BlockByHeight(height);if err!=nil{return err}
	if block.Height!=certificate.Height||block.PreviousHash!=tip.Hash||!block.VerifyHash(){return core.ErrInvalidBlock}
	if err=r.Ledger.ValidateBlock(block);err!=nil{return err}
	if r.Driver!=nil { if err=r.Driver.AcceptCommitCertificate(certificate);err!=nil{return err} }
	if err=r.Ledger.ApplyCertifiedBlocks([]core.Block{block},[][]byte{rawCertificate});err!=nil{return err}
	if err=persistCommitCertificate(r.finalityDir,certificate);err!=nil{return err}
	if err=r.refreshNextValidatorSet();err!=nil{return err}
	if err=r.Pool.RemoveIncluded(block);err!=nil{return err}
	if !_removeCandidate(r.Candidates,p2p.Candidate{ChainID:r.Config.ChainID,Block:block}){return errors.New("block committed but candidate cleanup was not durable")}
	return nil
}

// ProposePendingBlock creates and stages a deterministic candidate, then asks
// the durable driver to sign a proposal. It is callable only by the scheduled
// proposer for the current round; it never directly applies the block.
func (r *Runtime) ProposePendingBlock() (core.Block,error) {
	r.proposeMu.Lock()
	defer r.proposeMu.Unlock()
	if r.SafetyHalted(){return core.Block{},ErrSafetyHalted}
	if !r.Config.ValidatorEnabled||r.Driver==nil||r.Service==nil{return core.Block{},errors.New("validator runtime is not enabled")}
	snapshot:=r.Driver.Snapshot()
	if snapshot.CommittedHash!=""{return core.Block{},consensus.ErrAlreadyCommitted}
	height:=r.Ledger.Height()+1
	proposer:=r.ValidatorSet.Proposer(height,snapshot.Round)
	if string(proposer.PublicKey)!=string(r.ProducerPublicKey){return core.Block{},consensus.ErrInvalidProposal}
	validRound,proof,err:=r.Driver.ProposalContext();if err!=nil{return core.Block{},err}
	var block core.Block
	if validRound>=0 {
		timeoutCert,ok:=r.Driver.TimeoutCertificate(snapshot.Round-1);if !ok{return core.Block{},consensus.ErrInvalidTimeout}
		lockedHash,lockedRound,lockErr:=timeoutCert.HighestLock();if lockErr!=nil||lockedRound!=validRound{return core.Block{},consensus.ErrInvalidTimeout}
		block,err=r.Candidates.Get(r.Config.ChainID,height,lockedHash);if err!=nil{return core.Block{},err}
		if err=r.Ledger.ValidateBlock(block);err!=nil{return core.Block{},err}
	} else {
		selected,selectErr:=r.Pool.SelectCandidates(r.Ledger.Account,core.DefaultFeePolicy(),mempool.SelectionLimits{MaxTransactions:100,MaxResourceUnits:100000,MaxBytes:1<<20})
		if selectErr!=nil{return core.Block{},selectErr}
		tip,tipErr:=r.Ledger.BlockByHeight(r.Ledger.Height());if tipErr!=nil{return core.Block{},tipErr}
		timestamp:=time.Now().Unix();if timestamp<tip.Timestamp{timestamp=tip.Timestamp}
		producer:=core.BlockProducer{Ledger:r.Ledger,ChainID:r.Config.ChainID,ProducerPublicKey:r.ProducerPublicKey,FeePolicy:core.DefaultFeePolicy(),Limits:core.BlockProductionLimits{MaxTransactions:100,MaxResourceUnits:100000,MaxEncodedBytes:1<<20}}
		block,err=producer.Produce(selected.Transactions,timestamp);if err!=nil{return core.Block{},err}
		if err=r.Candidates.Add(r.Config.ChainID,block,r.Ledger.ValidateBlock);err!=nil{return core.Block{},err}
	}
	proposal,vote,err:=r.Driver.ProposeWithValidRound(block.Hash,validRound,proof);if err!=nil{return core.Block{},err}
	if err=r.Service.BroadcastCandidateBlock(block);err!=nil{return core.Block{},err}
	if err=r.Service.BroadcastProposal(proposal);err!=nil{return core.Block{},err}
	if err=r.Service.BroadcastVote(vote);err!=nil{return core.Block{},err}
	return block,nil
}

func (r *Runtime) Start(ctx context.Context) error {
	if r.SafetyHalted(){return ErrSafetyHalted}
	if err:=r.Node.Start(r.Config.ListenAddress);err!=nil{return err}
	if len(r.Config.Seeds)>0{_ = r.Service.Bootstrap(r.Config.Seeds)}
	api:=NewAPIServer(r)
	if err:=api.Start(r.Config.APIAddress);err!=nil{_ = r.Node.Close();return err}
	r.API=api
	maintenanceCtx,cancel:=context.WithCancel(ctx);r.cancel=cancel
	r.maintenance.Add(1)
	go func(){defer r.maintenance.Done();_ = r.Service.RunPeerMaintenance(maintenanceCtx,r.Config.Seeds,5*time.Second,30*time.Second)}()
	if r.Config.ValidatorEnabled {
		r.maintenance.Add(1)
		go func(){defer r.maintenance.Done();r.runConsensusRounds(maintenanceCtx)}()
	}
	return nil
}

// runConsensusRounds drives proposer attempts and signed timeout progression.
// The durable Driver remains the authority for round changes and signer safety;
// this loop only schedules one proposal attempt and one timeout per observed round.
func (r *Runtime) runConsensusRounds(ctx context.Context) {
	interval:=r.consensusRoundTimeout/10
	if interval<25*time.Millisecond{interval=25*time.Millisecond}
	ticker:=time.NewTicker(interval)
	defer ticker.Stop()
	observedRound:=uint64(^uint64(0))
	var roundStarted time.Time
	proposalAttempted:=false
	timeoutAttempted:=false
	for {
		select {
		case <-ctx.Done(): return
		case <-ticker.C:
		}
		if r.Driver==nil||r.Service==nil{return}
		snapshot:=r.Driver.Snapshot()
		if snapshot.CommittedHash!=""{return}
		if snapshot.Round!=observedRound {
			observedRound=snapshot.Round
			roundStarted=time.Now()
			proposalAttempted=false
			timeoutAttempted=false
		}
		if !proposalAttempted {
			proposer:=r.ValidatorSet.Proposer(r.Ledger.Height()+1,snapshot.Round)
			if string(proposer.PublicKey)==string(r.ProducerPublicKey) {
				proposalAttempted=true
				_,_ = r.ProposePendingBlock()
			}
		}
		if !timeoutAttempted&&time.Since(roundStarted)>=r.consensusRoundTimeout {
			timeoutAttempted=true
			message,_,_,err:=r.Driver.Timeout()
			if err==nil{_ = r.Service.BroadcastTimeout(message)}
		}
	}
}

func (r *Runtime) Close() error {
	r.closeOnce.Do(func(){
		if r.cancel!=nil{r.cancel()}
		if r.API!=nil{r.closeErr=errors.Join(r.closeErr,r.API.Close(context.Background()))}
		if r.Node!=nil{r.closeErr=errors.Join(r.closeErr,r.Node.Close())}
		r.maintenance.Wait()
		if r.Driver!=nil{r.closeErr=errors.Join(r.closeErr,r.Driver.Close())}
		if r.ValidatorHistory!=nil{r.closeErr=errors.Join(r.closeErr,r.ValidatorHistory.Close())}
		if r.Ledger!=nil{r.closeErr=errors.Join(r.closeErr,r.Ledger.Close())}
	})
	return r.closeErr
}
