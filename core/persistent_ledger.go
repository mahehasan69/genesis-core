package core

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
	"reflect"

	"github.com/mahehasan69/genesis-core/economics"
	"sync"
)

var (
	ErrPersistentLedger = errors.New("invalid persistent ledger state")
	ErrPersistentLedgerUnavailable = errors.New("persistent ledger requires restart after storage failure")
	ErrGenesisMismatch = errors.New("configured genesis allocations do not match persisted ledger")
	ErrLedgerChainMismatch = errors.New("configured chain identifier does not match persisted ledger")
)

const persistentLedgerVersion = 15

type persistentLedgerState struct {
	Version int
	ChainID string
	GenesisHash string
	GenesisAllocations map[string]uint64
	EconomicPolicy economics.Policy
	GenesisValidators []GenesisValidator
	Blocks []Block
	StateRoot string
}

type persistentLedgerEnvelope struct {
	Payload json.RawMessage
	SHA256 string
}

// PersistentLedger stores the canonical block history and rebuilds account
// state by replaying every block. A failed disk write never publishes the
// candidate ledger in memory; after any write error the instance is poisoned
// until reopened because a post-rename sync error is ambiguous.
type PersistentLedger struct {
	mu sync.Mutex
	path string
	ledger *Ledger
	genesis map[string]uint64
	genesisHash string
	genesisValidators []GenesisValidator
	poisoned bool
	blockIndex map[uint64]int
	txIndex map[string]TransactionLocation
	persist func(string, persistentLedgerState) error
}

func cloneGenesisValidators(src []GenesisValidator) []GenesisValidator { if len(src)==0{return nil};out:=make([]GenesisValidator,len(src));for i,v:=range src{out[i]=GenesisValidator{PublicKey:append([]byte(nil),v.PublicKey...),Power:v.Power}};return out }

func cloneAllocations(src map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(src))
	for k, v := range src { out[k] = v }
	return out
}

func cloneBlock(b Block) Block {
	return cloneBlockData(b)
}

func cloneLedger(src *Ledger) *Ledger {
	out := &Ledger{accounts: make(map[string]Account, len(src.accounts)), blocks: make([]Block, len(src.blocks)), chainID:src.chainID, feePolicy:src.feePolicy, genesisAllocations:cloneAllocations(src.genesisAllocations), economicState:src.economicState.Clone(), economicPolicy:src.economicPolicy}
	for k, v := range src.accounts { out.accounts[k] = v }
	for i, b := range src.blocks { out.blocks[i] = cloneBlock(b) }
	out.receipts = make(map[string]TransactionReceipt,len(src.receipts))
	for id,receipt := range src.receipts { out.receipts[id]=receipt }
	return out
}

func persistentState(genesis map[string]uint64, ledger *Ledger,genesisHash string,validators []GenesisValidator) persistentLedgerState {
	blocks := make([]Block, len(ledger.blocks))
	for i, b := range ledger.blocks { blocks[i] = cloneBlock(b) }
	return persistentLedgerState{Version:persistentLedgerVersion, ChainID:ledger.chainID, GenesisHash:genesisHash, GenesisAllocations:cloneAllocations(genesis), EconomicPolicy:ledger.economicPolicy, GenesisValidators:cloneGenesisValidators(validators), Blocks:blocks, StateRoot:ledger.StateRoot()}
}

func persistLedgerState(path string, state persistentLedgerState) error {
	payload, err := json.Marshal(state)
	if err != nil { return err }
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(persistentLedgerEnvelope{Payload:payload, SHA256:hex.EncodeToString(sum[:])})
	if err != nil { return err }
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil { return err }
	tmp, err := os.CreateTemp(dir, ".genesis-ledger-*")
	if err != nil { return err }
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err != nil { _ = tmp.Close(); return err }
	if _, err = tmp.Write(data); err != nil { _ = tmp.Close(); return err }
	if err = tmp.Sync(); err != nil { _ = tmp.Close(); return err }
	if err = tmp.Close(); err != nil { return err }
	if err = os.Rename(name, path); err != nil { return err }
	dirFile, err := os.Open(dir)
	if err != nil { return err }
	defer dirFile.Close()
	return dirFile.Sync()
}

func recoverPersistentLedger(path string, expectedChainID string, expectedGenesisHash string, expectedGenesis map[string]uint64, expectedPolicy economics.Policy,expectedValidators []GenesisValidator) (*Ledger, error) {
	data, err := os.ReadFile(path)
	if err != nil { return nil, err }
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var env persistentLedgerEnvelope
	if err = dec.Decode(&env); err != nil { return nil, fmt.Errorf("%w: %v", ErrPersistentLedger, err) }
	if err = dec.Decode(new(any)); err != io.EOF { return nil, ErrPersistentLedger }
	sum := sha256.Sum256(env.Payload)
	if env.SHA256 != hex.EncodeToString(sum[:]) { return nil, ErrPersistentLedger }
	pd := json.NewDecoder(bytes.NewReader(env.Payload))
	pd.DisallowUnknownFields()
	var state persistentLedgerState
	if err = pd.Decode(&state); err != nil { return nil, fmt.Errorf("%w: %v", ErrPersistentLedger, err) }
	if err = pd.Decode(new(any)); err != io.EOF { return nil, ErrPersistentLedger }
	if state.Version != persistentLedgerVersion || len(state.Blocks) == 0 || !reflect.DeepEqual(state.GenesisAllocations, expectedGenesis) {
		if !reflect.DeepEqual(state.GenesisAllocations, expectedGenesis) { return nil, ErrGenesisMismatch }
		return nil, ErrPersistentLedger
	}
	if state.ChainID != expectedChainID { return nil, ErrLedgerChainMismatch }
	if state.GenesisHash!=expectedGenesisHash{return nil,ErrLedgerGenesisHashMismatch}
	if state.EconomicPolicy != expectedPolicy { return nil, economics.ErrInvalidPolicy }
	if !reflect.DeepEqual(state.GenesisValidators,expectedValidators){return nil,ErrGenesisMismatch}
	genesis := state.Blocks[0]
	if genesis.Height != 0 || genesis.PreviousHash != "" || len(genesis.Transactions) != 0 || !genesis.VerifyHash() {
		return nil, ErrPersistentLedger
	}
	var ledger *Ledger
	if expectedChainID=="" { ledger,err=NewLedgerWithEconomicPolicy(state.GenesisAllocations,expectedPolicy) } else { ledger,err=NewLedgerForChainWithEconomicPolicyAndValidators(expectedChainID,state.GenesisAllocations,expectedPolicy,expectedValidators) }
	if err!=nil{return nil,err}
	// The canonical ledger genesis must commit to the configured initial
	// account state, not merely be any valid height-zero block.
	if genesis.Hash != ledger.blocks[0].Hash { return nil, ErrPersistentLedger }
	ledger.blocks[0] = cloneBlock(genesis)
	for _, block := range state.Blocks[1:] {
		if err := ledger.ApplyBlock(cloneBlock(block)); err != nil { return nil, fmt.Errorf("%w: %v", ErrPersistentLedger, err) }
	}
	if state.StateRoot == "" || state.StateRoot != ledger.StateRoot() { return nil, ErrPersistentLedger }
	return ledger, nil
}

// OpenPersistentLedger creates a new ledger or strictly recovers an existing
// one. Existing state is never silently replaced when corrupt or incompatible.
func OpenPersistentLedger(path string, genesisAllocations map[string]uint64) (*PersistentLedger, error) {
	return OpenPersistentLedgerForGenesisWithPolicy(path,"","",genesisAllocations,economics.NoIssuancePolicy())
}

// OpenPersistentLedgerForChain opens a ledger whose transaction signatures
// are required to carry the configured chain identifier.
func OpenPersistentLedgerForChain(path, chainID string, genesisAllocations map[string]uint64) (*PersistentLedger,error){
	return OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesisAllocations,economics.NoIssuancePolicy())
}

// OpenPersistentLedgerForGenesis binds JSON persistence to the exact genesis fingerprint.
func OpenPersistentLedgerForGenesis(path,chainID,genesisHash string,genesisAllocations map[string]uint64)(*PersistentLedger,error){
	return OpenPersistentLedgerForGenesisWithPolicy(path,chainID,genesisHash,genesisAllocations,economics.NoIssuancePolicy())
}

func OpenPersistentLedgerForGenesisWithPolicy(path,chainID,genesisHash string,genesisAllocations map[string]uint64,policy economics.Policy)(*PersistentLedger,error){
	return OpenPersistentLedgerForGenesisWithPolicyAndValidators(path,chainID,genesisHash,genesisAllocations,policy,nil)
}

func OpenPersistentLedgerForGenesisWithPolicyAndValidators(path,chainID,genesisHash string,genesisAllocations map[string]uint64,policy economics.Policy,validators []GenesisValidator)(*PersistentLedger,error){
	validators=cloneGenesisValidators(validators)
	if path == "" || (genesisHash!=""&&!validHashString(genesisHash)) || validateEconomicPolicyForGenesis(genesisAllocations,policy)!=nil { return nil, ErrPersistentLedger }
	if genesisHash!=""&&chainID!=""{expected,hashErr:=CalculateGenesisHashWithEconomicPolicy(chainID,genesisAllocations,validators,DefaultFeePolicy(),policy);if hashErr!=nil||expected!=genesisHash{return nil,ErrGenesisMismatch}}
	genesis := cloneAllocations(genesisAllocations)
	var ledger *Ledger
	var err error
	_, err = os.Stat(path)
	if err == nil {
		ledger, err = recoverPersistentLedger(path, chainID, genesisHash, genesis, policy,validators)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
		if chainID == "" { ledger,err = NewLedgerWithEconomicPolicy(genesis,policy) } else { ledger,err = NewLedgerForChainWithEconomicPolicyAndValidators(chainID,genesis,policy,validators) }
		if err == nil { err = persistLedgerState(path, persistentState(genesis, ledger,genesisHash,validators)) }
	}
	if err != nil { return nil, err }
	p := &PersistentLedger{path:path, ledger:ledger, genesis:genesis, genesisHash:genesisHash, genesisValidators:cloneGenesisValidators(validators), persist:persistLedgerState}
	p.rebuildIndexesLocked()
	return p, nil
}

func (p *PersistentLedger) Account(id string) Account {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ledger.Account(id)
}

func (p *PersistentLedger) Blocks() []Block {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ledger.Blocks()
}

func (p *PersistentLedger) PreviewStateRoot(block Block) (string,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if p.poisoned{return "",ErrPersistentLedgerUnavailable}
	return p.ledger.PreviewStateRoot(block)
}

func (p *PersistentLedger) ValidateBlock(block Block) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.poisoned{return ErrPersistentLedgerUnavailable}
	return cloneLedger(p.ledger).ApplyBlock(block)
}

func (p *PersistentLedger) ApplyBlock(block Block) error {
	return p.ApplyBlocks([]Block{block})
}

// ApplyBlocks validates and commits a complete contiguous batch as one durable
// ledger generation. A bad block or persistence failure publishes none of it.
func (p *PersistentLedger) ApplyBlocks(blocks []Block) error {
	if len(blocks)==0 { return ErrInvalidBlock }
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.poisoned { return ErrPersistentLedgerUnavailable }
	next := cloneLedger(p.ledger)
	for _,block:=range blocks {
		if err:=next.ApplyBlock(cloneBlock(block));err!=nil{return err}
	}
	if err:=p.persist(p.path,persistentState(p.genesis,next,p.genesisHash,p.genesisValidators));err!=nil {
		p.poisoned=true
		return err
	}
	p.ledger=next
	p.rebuildIndexesLocked()
	return nil
}

 
func (p *PersistentLedger) SupplySummary() (SupplySummary,error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.poisoned{return SupplySummary{},ErrPersistentLedgerUnavailable}
	return p.ledger.SupplySummary()
}

 
func (p *PersistentLedger) AccountProof(id string) (AccountProof,error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.poisoned{return AccountProof{},ErrPersistentLedgerUnavailable}
	return p.ledger.AccountProof(id)
}

func (p *PersistentLedger) EconomicStateRootForTransactions(transactions []Transaction,height uint64)(string,error){
	p.mu.Lock();defer p.mu.Unlock()
	if p.poisoned{return "",ErrPersistentLedgerUnavailable}
	return p.ledger.EconomicStateRootForTransactions(transactions,height)
}
func (p *PersistentLedger) EconomicExecutionForTransactions(transactions []Transaction,height uint64)(string,economics.BalanceChanges,error){
	p.mu.Lock();defer p.mu.Unlock()
	if p.poisoned{return "",economics.BalanceChanges{},ErrPersistentLedgerUnavailable}
	return p.ledger.EconomicExecutionForTransactions(transactions,height)
}

// ValidatorSetForTransactions previews the deterministic post-block validator
// set while holding the same lock used by the persistent ledger's other reads.
func (p *PersistentLedger) ValidatorSetForTransactions(transactions []Transaction,height uint64)([]GenesisValidator,string,error){
	p.mu.Lock();defer p.mu.Unlock()
	if p.poisoned{return nil,"",ErrPersistentLedgerUnavailable}
	return p.ledger.ValidatorSetForTransactions(transactions,height)
}

func (p *PersistentLedger) EconomicStateSnapshot()(economics.State,error){
	p.mu.Lock();defer p.mu.Unlock()
	if p.poisoned{return economics.State{},ErrPersistentLedgerUnavailable}
	return p.ledger.EconomicStateSnapshot(),nil
}
