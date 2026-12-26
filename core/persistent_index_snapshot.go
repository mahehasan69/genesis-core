package core

import (
	"errors"
	"fmt"
	"os"

	"github.com/mahehasan69/genesis-core/economics"
)

var (
	ErrBlockNotFound = errors.New("block not found")
	ErrTransactionNotFound = errors.New("transaction not found")
	ErrInvalidRange = errors.New("invalid block range")
	ErrSnapshotPath = errors.New("snapshot path must differ from ledger path")
)

const MaxLedgerQueryRange = 1000

type TransactionLocation struct {
	Height uint64
	Index int
}

func (p *PersistentLedger) rebuildIndexesLocked() {
	p.blockIndex = make(map[uint64]int, len(p.ledger.blocks))
	p.txIndex = make(map[string]TransactionLocation)
	for blockIndex, block := range p.ledger.blocks {
		p.blockIndex[block.Height] = blockIndex
		for txIndex, tx := range block.Transactions {
			p.txIndex[tx.ID()] = TransactionLocation{Height:block.Height, Index:txIndex}
		}
	}
}

func (p *PersistentLedger) EconomicStateRoot()string{
	p.mu.Lock();defer p.mu.Unlock()
	return p.ledger.EconomicStateRoot()
}

func (p *PersistentLedger) Height() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ledger.blocks[len(p.ledger.blocks)-1].Height
}

func (p *PersistentLedger) StateRoot() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ledger.StateRoot()
}

func (p *PersistentLedger) BlockByHeight(height uint64) (Block, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	index, ok := p.blockIndex[height]
	if !ok { return Block{}, ErrBlockNotFound }
	return cloneBlock(p.ledger.blocks[index]), nil
}

// BlocksRange returns an inclusive height range. Queries are bounded to avoid
// accidentally allocating an unbounded response from an untrusted caller.
func (p *PersistentLedger) BlocksRange(from, to uint64) ([]Block, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if to < from || to-from >= MaxLedgerQueryRange { return nil, ErrInvalidRange }
	out := make([]Block, 0, int(to-from+1))
	for height:=from; height<=to; height++ {
		index, ok := p.blockIndex[height]
		if !ok { return nil, ErrBlockNotFound }
		out = append(out, cloneBlock(p.ledger.blocks[index]))
	}
	return out,nil
}

func (p *PersistentLedger) TransactionByID(id string) (Transaction, TransactionLocation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	location,ok:=p.txIndex[id]
	if !ok { return Transaction{},TransactionLocation{},ErrTransactionNotFound }
	blockIndex,ok:=p.blockIndex[location.Height]
	if !ok { return Transaction{},TransactionLocation{},ErrPersistentLedger }
	txIndex:=location.Index
	if txIndex<0 || txIndex>=len(p.ledger.blocks[blockIndex].Transactions) { return Transaction{},TransactionLocation{},ErrPersistentLedger }
	return cloneTransactionData(p.ledger.blocks[blockIndex].Transactions[txIndex]),location,nil
}

// ExportSnapshot writes a self-contained, checksummed snapshot using the same
// crash-safe file replacement protocol as the canonical ledger.
func (p *PersistentLedger) ExportSnapshot(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.poisoned { return ErrPersistentLedgerUnavailable }
	if path=="" || path==p.path { return ErrSnapshotPath }
	return persistLedgerState(path,persistentState(p.genesis,p.ledger,p.genesisHash,p.genesisValidators))
}

// ImportSnapshot validates the complete history and state root before creating
// a new persistent ledger at destination. It refuses to overwrite an existing file.
func ImportSnapshot(snapshotPath,destination string,genesis map[string]uint64) (*PersistentLedger,error) {
	return ImportSnapshotForChain(snapshotPath, destination, "", genesis)
}

// ImportSnapshotForChain imports only a snapshot whose persisted chain ID and
// genesis allocations match the requested destination network.
func ImportSnapshotForChain(snapshotPath,destination,chainID string,genesis map[string]uint64) (*PersistentLedger,error) {
	return ImportSnapshotForGenesis(snapshotPath,destination,chainID,"",genesis)
}

// ImportSnapshotForGenesis also verifies the snapshot's immutable genesis fingerprint.
func ImportSnapshotForGenesis(snapshotPath,destination,chainID,genesisHash string,genesis map[string]uint64)(*PersistentLedger,error){
	return ImportSnapshotForGenesisWithPolicy(snapshotPath,destination,chainID,genesisHash,genesis,economics.NoIssuancePolicy())
}

// ImportSnapshotForGenesisWithPolicy imports a snapshot under the exact
// economic policy committed by the destination network's genesis.
func ImportSnapshotForGenesisWithPolicy(snapshotPath,destination,chainID,genesisHash string,genesis map[string]uint64,policy economics.Policy)(*PersistentLedger,error){
	return ImportSnapshotForGenesisWithPolicyAndValidators(snapshotPath,destination,chainID,genesisHash,genesis,policy,nil)
}

// ImportSnapshotForGenesisWithPolicyAndValidators imports a snapshot while
// verifying the exact genesis validator set committed by the destination.
func ImportSnapshotForGenesisWithPolicyAndValidators(snapshotPath,destination,chainID,genesisHash string,genesis map[string]uint64,policy economics.Policy,validators []GenesisValidator)(*PersistentLedger,error){
	if snapshotPath=="" || destination=="" || snapshotPath==destination || (genesisHash!=""&&!validHashString(genesisHash)) { return nil,ErrSnapshotPath }
	if _,err:=os.Stat(destination); err==nil { return nil,fmt.Errorf("destination already exists") } else if !errors.Is(err,os.ErrNotExist) { return nil,err }
	validators=cloneGenesisValidators(validators)
	ledger,err:=recoverPersistentLedger(snapshotPath,chainID,genesisHash,cloneAllocations(genesis),policy,validators)
	if err!=nil { return nil,err }
	if err=persistLedgerState(destination,persistentState(genesis,ledger,genesisHash,validators));err!=nil{return nil,err}
	return OpenPersistentLedgerForGenesisWithPolicyAndValidators(destination,chainID,genesisHash,genesis,policy,validators)
}

func (p *PersistentLedger) ReceiptByTxID(id string) (TransactionReceipt,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if p.poisoned { return TransactionReceipt{},ErrPersistentLedgerUnavailable }
	return p.ledger.ReceiptByTxID(id)
}

func (p *PersistentLedger) ReceiptsByBlock(height uint64) ([]TransactionReceipt,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if p.poisoned { return nil,ErrPersistentLedgerUnavailable }
	return p.ledger.ReceiptsByBlock(height)
}

func (p *PersistentLedger) ExecutionSummary(height uint64) (ExecutionSummary,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if p.poisoned { return ExecutionSummary{},ErrPersistentLedgerUnavailable }
	return p.ledger.ExecutionSummary(height)
}
