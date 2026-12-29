package core

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"github.com/mahehasan69/genesis-core/economics"
	bolt "go.etcd.io/bbolt"
)

var (
	ErrBoltLedgerUnavailable = errors.New("bolt ledger requires restart after storage failure")
	ErrBoltLedgerClosed = errors.New("bolt ledger is closed")
	ErrDuplicateStoredTransaction = errors.New("duplicate transaction identifier in canonical history")
	ErrLedgerGenesisHashMismatch = errors.New("configured genesis fingerprint does not match persisted ledger")
	ErrCommitCertificateBlockMismatch = errors.New("commit certificate does not match canonical block")
)

var (
	boltMetaBucket = []byte("meta")
	boltBlocksBucket = []byte("blocks")
	boltAccountsBucket = []byte("accounts")
	boltTransactionsBucket = []byte("transactions")
	boltReceiptsBucket = []byte("receipts")
	boltCertificatesBucket = []byte("commit_certificates")
	boltSchemaKey = []byte("schema_version")
	boltGenesisKey = []byte("genesis_allocations")
	boltChainIDKey = []byte("chain_id")
	boltGenesisHashKey = []byte("genesis_hash")
	boltHeightKey = []byte("height")
	boltStateRootKey = []byte("state_root")
	boltEconomicPolicyKey = []byte("economic_policy")
	boltGenesisValidatorsKey = []byte("genesis_validators")
)

const boltLedgerSchemaVersion uint64 = 18

// LedgerStore is the read/write surface shared by the JSON prototype and the
// embedded database implementation.
type LedgerStore interface {
	Account(string) Account
	Blocks() []Block
	ApplyBlock(Block) error
	ValidateBlock(Block) error
	ApplyBlocks([]Block) error
	Height() uint64
	EconomicStateRoot() string
	EconomicStateRootForTransactions([]Transaction,uint64)(string,error)
	EconomicExecutionForTransactions([]Transaction,uint64)(string,economics.BalanceChanges,error)
	ValidatorSetForTransactions([]Transaction,uint64)([]GenesisValidator,string,error)
	StateRoot() string
	PreviewStateRoot(Block) (string,error)
	BlockByHeight(uint64) (Block,error)
	BlocksRange(uint64,uint64) ([]Block,error)
	TransactionByID(string) (Transaction,TransactionLocation,error)
	ReceiptByTxID(string) (TransactionReceipt,error)
	ReceiptsByBlock(uint64) ([]TransactionReceipt,error)
	ExecutionSummary(uint64) (ExecutionSummary,error)
	SupplySummary() (SupplySummary,error)
	AccountProof(string) (AccountProof,error)
}

type BoltLedger struct {
	mu sync.Mutex
	db *bolt.DB
	ledger *Ledger
	genesis map[string]uint64
	chainID string
	genesisHash string
	genesisValidators []GenesisValidator
	economicPolicy economics.Policy
	poisoned bool
	closed bool
}

func boltHeightKeyBytes(height uint64) []byte {
	key:=make([]byte,8)
	binary.BigEndian.PutUint64(key,height)
	return key
}

func encodeTransactionLocation(location TransactionLocation) []byte {
	data:=make([]byte,12)
	binary.BigEndian.PutUint64(data[:8],location.Height)
	binary.BigEndian.PutUint32(data[8:],uint32(location.Index))
	return data
}

func decodeTransactionLocation(data []byte) (TransactionLocation,error) {
	if len(data)!=12 { return TransactionLocation{},ErrPersistentLedger }
	return TransactionLocation{Height:binary.BigEndian.Uint64(data[:8]),Index:int(binary.BigEndian.Uint32(data[8:]))},nil
}

func putJSON(bucket *bolt.Bucket,key []byte,value any) error {
	data,err:=json.Marshal(value)
	if err!=nil{return err}
	return bucket.Put(key,data)
}

func replaceBucketContents(bucket *bolt.Bucket, values map[string]Account) error {
	cursor:=bucket.Cursor()
	for key,_:=cursor.First();key!=nil;key,_=cursor.Next() {
		if err:=cursor.Delete();err!=nil{return err}
	}
	for id,account:=range values {
		if err:=putJSON(bucket,[]byte(id),account);err!=nil{return err}
	}
	return nil
}

// OpenBoltLedger opens a single-process embedded bbolt database. It creates a
// deterministic genesis on first use and strictly replays/validates existing
// block records and indexes on recovery.
func OpenBoltLedger(path string,genesisAllocations map[string]uint64) (*BoltLedger,error) {
	return OpenBoltLedgerForChain(path, "", genesisAllocations)
}

// OpenBoltLedgerForChain binds the embedded ledger to a chain ID and rejects
// transactions signed for another chain.
func OpenBoltLedgerForChain(path, chainID string, genesisAllocations map[string]uint64) (*BoltLedger,error) {
	return OpenBoltLedgerForGenesis(path,chainID,"",genesisAllocations)
}

// OpenBoltLedgerForGenesis binds persistent storage to the exact genesis fingerprint.
func OpenBoltLedgerForGenesis(path,chainID,genesisHash string,genesisAllocations map[string]uint64)(*BoltLedger,error){
	return OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,genesisHash,genesisAllocations,economics.NoIssuancePolicy())
}

// OpenBoltLedgerForGenesisWithEconomicPolicy binds the persistent ledger to
// the exact economic policy committed by its genesis fingerprint.
func OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,genesisHash string,genesisAllocations map[string]uint64,policy economics.Policy)(*BoltLedger,error){
	return OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,chainID,genesisHash,genesisAllocations,policy,nil)
}

// OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators commits the initial validator-set fingerprint into the genesis block.
func OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,chainID,genesisHash string,genesisAllocations map[string]uint64,policy economics.Policy,validators []GenesisValidator)(*BoltLedger,error){
	var initialLedger *Ledger
	var policyErr error
	if chainID==""{if len(validators)>0{return nil,ErrInvalidGenesisConfig};initialLedger,policyErr=NewLedgerWithEconomicPolicy(genesisAllocations,policy)}else{initialLedger,policyErr=NewLedgerForChainWithEconomicPolicyAndValidators(chainID,genesisAllocations,policy,validators)}
	if policyErr!=nil{return nil,policyErr}
	if genesisHash!=""&&chainID!=""{expected,hashErr:=CalculateGenesisHashWithEconomicPolicy(chainID,genesisAllocations,validators,DefaultFeePolicy(),policy);if hashErr!=nil||expected!=genesisHash{return nil,ErrGenesisMismatch}}
	if path=="" || len(chainID)>256 || (genesisHash!=""&&!validHashString(genesisHash)) { return nil,ErrPersistentLedger }
	dir:=filepath.Dir(path)
	if err:=os.MkdirAll(dir,0700);err!=nil{return nil,err}
	db,err:=bolt.Open(path,0600,&bolt.Options{Timeout:2*time.Second})
	if err!=nil{return nil,err}
	store:=&BoltLedger{db:db,genesis:cloneAllocations(genesisAllocations),chainID:chainID,genesisHash:genesisHash,genesisValidators:cloneGenesisValidators(validators),economicPolicy:policy}
	err=db.Update(func(tx *bolt.Tx)error{
		for _,name:=range [][]byte{boltMetaBucket,boltBlocksBucket,boltAccountsBucket,boltTransactionsBucket,boltReceiptsBucket,boltCertificatesBucket} {
			if _,e:=tx.CreateBucketIfNotExists(name);e!=nil{return e}
		}
		meta:=tx.Bucket(boltMetaBucket)
		if meta.Get(boltSchemaKey)==nil {
			if tx.Bucket(boltBlocksBucket).Stats().KeyN!=0 || tx.Bucket(boltAccountsBucket).Stats().KeyN!=0 || tx.Bucket(boltTransactionsBucket).Stats().KeyN!=0 || tx.Bucket(boltReceiptsBucket).Stats().KeyN!=0 || meta.Stats().KeyN!=0 {
				return ErrPersistentLedger
			}
			genesis:=initialLedger
			if e:=putJSON(meta,boltSchemaKey,boltLedgerSchemaVersion);e!=nil{return e}
			if e:=putJSON(meta,boltGenesisKey,store.genesis);e!=nil{return e}
			if e:=putJSON(meta,boltChainIDKey,store.chainID);e!=nil{return e}
			if e:=putJSON(meta,boltGenesisHashKey,store.genesisHash);e!=nil{return e}
			if e:=putJSON(meta,boltEconomicPolicyKey,store.economicPolicy);e!=nil{return e}
			if e:=putJSON(meta,boltGenesisValidatorsKey,store.genesisValidators);e!=nil{return e}
			if e:=putJSON(meta,boltHeightKey,uint64(0));e!=nil{return e}
			if e:=putJSON(meta,boltStateRootKey,genesis.StateRoot());e!=nil{return e}
			if e:=putJSON(tx.Bucket(boltBlocksBucket),boltHeightKeyBytes(0),genesis.blocks[0]);e!=nil{return e}
			if e:=replaceBucketContents(tx.Bucket(boltAccountsBucket),genesis.accounts);e!=nil{return e}
			return nil
		}
		return nil
	})
	if err==nil { store.ledger,err=store.recover() }
	if err!=nil { _=db.Close();return nil,err }
	return store,nil
}

func (p *BoltLedger) recover() (*Ledger,error) {
	var recovered *Ledger
	err:=p.db.View(func(tx *bolt.Tx)error{
		meta:=tx.Bucket(boltMetaBucket)
		if meta==nil || tx.Bucket(boltBlocksBucket)==nil || tx.Bucket(boltAccountsBucket)==nil || tx.Bucket(boltTransactionsBucket)==nil {return ErrPersistentLedger}
		var version uint64
		if err:=json.Unmarshal(meta.Get(boltSchemaKey),&version);err!=nil || version!=boltLedgerSchemaVersion{return ErrPersistentLedger}
		var storedGenesis map[string]uint64
		if err:=json.Unmarshal(meta.Get(boltGenesisKey),&storedGenesis);err!=nil{return ErrPersistentLedger}
		if !reflect.DeepEqual(storedGenesis,p.genesis){return ErrGenesisMismatch}
		var storedChainID string
		if err:=json.Unmarshal(meta.Get(boltChainIDKey),&storedChainID);err!=nil{return ErrPersistentLedger}
		if storedChainID != p.chainID { return ErrLedgerChainMismatch }
		var storedGenesisHash string
		if err:=json.Unmarshal(meta.Get(boltGenesisHashKey),&storedGenesisHash);err!=nil{return ErrPersistentLedger}
		if storedGenesisHash!=p.genesisHash{return ErrLedgerGenesisHashMismatch}
		var storedEconomicPolicy economics.Policy
		if err:=json.Unmarshal(meta.Get(boltEconomicPolicyKey),&storedEconomicPolicy);err!=nil||storedEconomicPolicy!=p.economicPolicy{return economics.ErrInvalidPolicy}
		var storedValidators []GenesisValidator
		if err:=json.Unmarshal(meta.Get(boltGenesisValidatorsKey),&storedValidators);err!=nil||!reflect.DeepEqual(storedValidators,p.genesisValidators){return ErrGenesisMismatch}
		var storedHeight uint64
		if err:=json.Unmarshal(meta.Get(boltHeightKey),&storedHeight);err!=nil{return ErrPersistentLedger}
		var storedRoot string
		if err:=json.Unmarshal(meta.Get(boltStateRootKey),&storedRoot);err!=nil{return ErrPersistentLedger}
		var initErr error
		if p.chainID==""{recovered,initErr=NewLedgerWithEconomicPolicy(storedGenesis,p.economicPolicy)}else{recovered,initErr=NewLedgerForChainWithEconomicPolicyAndValidators(p.chainID,storedGenesis,p.economicPolicy,storedValidators)}
		if initErr!=nil{return initErr}
		blocks:=tx.Bucket(boltBlocksBucket)
		cursor:=blocks.Cursor()
		key,value:=cursor.First()
		expected:=uint64(0)
		for key!=nil {
			if len(key)!=8 || binary.BigEndian.Uint64(key)!=expected{return ErrPersistentLedger}
			var block Block
			if err:=json.Unmarshal(value,&block);err!=nil{return ErrPersistentLedger}
			if expected==0 {
				if block.Height!=0 || block.PreviousHash!="" || !block.VerifyHash() || block.Hash!=recovered.blocks[0].Hash{return ErrPersistentLedger}
			} else if err:=recovered.ApplyBlock(block);err!=nil{return fmt.Errorf("%w: %v",ErrPersistentLedger,err)}
			expected++
			key,value=cursor.Next()
		}
		if expected==0 || expected-1!=storedHeight || recovered.StateRoot()!=storedRoot{return ErrPersistentLedger}
		if err:=verifyBoltIndexes(tx,recovered);err!=nil{return err}
		if err:=verifyBoltReceipts(tx,recovered);err!=nil{return err}
		if err:=verifyBoltCertificates(tx,recovered);err!=nil{return err}
		return nil
	})
	return recovered,err
}

func verifyBoltIndexes(tx *bolt.Tx,ledger *Ledger) error {
	accounts:=tx.Bucket(boltAccountsBucket)
	seenAccounts:=0
	err:=accounts.ForEach(func(key,value []byte)error{
		var account Account
		if err:=json.Unmarshal(value,&account);err!=nil{return ErrPersistentLedger}
		expected,ok:=ledger.accounts[string(key)]
		if !ok || expected!=account{return ErrPersistentLedger}
		seenAccounts++
		return nil
	})
	if err!=nil || seenAccounts!=len(ledger.accounts){return ErrPersistentLedger}
	expectedTx:=make(map[string]TransactionLocation)
	for _,block:=range ledger.blocks {for i,tx:=range block.Transactions {id:=tx.ID();if _,ok:=expectedTx[id];ok{return ErrDuplicateStoredTransaction};expectedTx[id]=TransactionLocation{Height:block.Height,Index:i}}}
	storedTx:=tx.Bucket(boltTransactionsBucket)
	seen:=0
	err=storedTx.ForEach(func(key,value []byte)error{
		location,e:=decodeTransactionLocation(value);if e!=nil{return e}
		expected,ok:=expectedTx[string(key)]
		if !ok || expected!=location{return ErrPersistentLedger}
		seen++
		return nil
	})
	if err!=nil || seen!=len(expectedTx){return ErrPersistentLedger}
	return nil
}

func verifyBoltCertificates(tx *bolt.Tx, ledger *Ledger) error {
	bucket:=tx.Bucket(boltCertificatesBucket)
	if bucket==nil{return ErrPersistentLedger}
	return bucket.ForEach(func(key, value []byte)error{
		if len(key)!=8{return ErrPersistentLedger}
		height:=binary.BigEndian.Uint64(key)
		if height>=uint64(len(ledger.blocks)){return ErrPersistentLedger}
		var record storedCommitCertificate
		if json.Unmarshal(value,&record)!=nil || len(record.Certificate)==0 || record.BlockHash!=ledger.blocks[height].Hash{return ErrPersistentLedger}
		return nil
	})
}

func (p *BoltLedger) available() error {
	if p.closed{return ErrBoltLedgerClosed}
	if p.poisoned{return ErrBoltLedgerUnavailable}
	return nil
}

func (p *BoltLedger) ValidateBlock(block Block) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err:=p.available();err!=nil{return err}
	return cloneLedger(p.ledger).ApplyBlock(block)
}

func (p *BoltLedger) ApplyBlock(block Block) error {return p.ApplyBlocks([]Block{block})}

// ApplyBlocks atomically commits canonical blocks and all derived ledger indexes.
func (p *BoltLedger) ApplyBlocks(blocks []Block) error {
	return p.applyBlocks(blocks, nil)
}

// ApplyCertifiedBlocks atomically commits a contiguous block batch together
// with the exact JSON-encoded commit certificate for each block. Certificate
// cryptographic verification is performed by the node runtime before calling
// this storage boundary; bbolt guarantees neither side can commit alone.
func (p *BoltLedger) ApplyCertifiedBlocks(blocks []Block, certificates [][]byte) error {
	if len(blocks)==0 || len(blocks)!=len(certificates) { return ErrInvalidBlock }
	for _, certificate := range certificates { if len(certificate)==0 { return ErrInvalidBlock } }
	return p.applyBlocks(blocks, certificates)
}

type storedCommitCertificate struct {
	BlockHash string `json:"block_hash"`
	Certificate []byte `json:"certificate"`
}

func (p *BoltLedger) applyBlocks(blocks []Block, certificates [][]byte) error {
	if len(blocks)==0{return ErrInvalidBlock}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err:=p.available();err!=nil{return err}
	next:=cloneLedger(p.ledger)
	for _,block:=range blocks {if err:=next.ApplyBlock(cloneBlock(block));err!=nil{return err}}
	err:=p.db.Update(func(tx *bolt.Tx)error{
		blockBucket:=tx.Bucket(boltBlocksBucket)
		txBucket:=tx.Bucket(boltTransactionsBucket)
		receiptBucket:=tx.Bucket(boltReceiptsBucket)
		certificateBucket:=tx.Bucket(boltCertificatesBucket)
		for index,block:=range blocks {
			if err:=putJSON(blockBucket,boltHeightKeyBytes(block.Height),block);err!=nil{return err}
			if certificates!=nil {
				if certificateBucket.Get(boltHeightKeyBytes(block.Height))!=nil { return ErrPersistentLedger }
				if err:=putJSON(certificateBucket,boltHeightKeyBytes(block.Height),storedCommitCertificate{BlockHash:block.Hash,Certificate:append([]byte(nil),certificates[index]...)});err!=nil{return err}
			}
			for txIndex,transaction:=range block.Transactions {
				id:=[]byte(transaction.ID())
				if txBucket.Get(id)!=nil{return ErrDuplicateStoredTransaction}
				if err:=txBucket.Put(id,encodeTransactionLocation(TransactionLocation{Height:block.Height,Index:txIndex}));err!=nil{return err}
				receipt,e:=next.ReceiptByTxID(transaction.ID());if e!=nil{return e}
				if err:=putJSON(receiptBucket,id,receipt);err!=nil{return err}
			}
		}
		if err:=replaceBucketContents(tx.Bucket(boltAccountsBucket),next.accounts);err!=nil{return err}
		meta:=tx.Bucket(boltMetaBucket)
		if err:=putJSON(meta,boltHeightKey,uint64(len(next.blocks)-1));err!=nil{return err}
		return putJSON(meta,boltStateRootKey,next.StateRoot())
	})
	if err!=nil {p.poisoned=true;return err}
	p.ledger=next
	return nil
}

// StoreCommitCertificate durably attaches a certificate to an already
// canonical block. Identical retries are idempotent; conflicting certificates
// or block hashes are rejected.
func (p *BoltLedger) StoreCommitCertificate(height uint64, blockHash string, certificate []byte) error {
	if len(certificate)==0 || blockHash=="" { return ErrInvalidBlock }
	p.mu.Lock()
	defer p.mu.Unlock()
	if err:=p.available();err!=nil{return err}
	if height>=uint64(len(p.ledger.blocks)) || p.ledger.blocks[height].Hash!=blockHash { return ErrCommitCertificateBlockMismatch }
	err:=p.db.Update(func(tx *bolt.Tx)error{
		bucket:=tx.Bucket(boltCertificatesBucket)
		key:=boltHeightKeyBytes(height)
		var existing storedCommitCertificate
		if raw:=bucket.Get(key);raw!=nil {
			if json.Unmarshal(raw,&existing)!=nil || existing.BlockHash!=blockHash { return ErrPersistentLedger }
			return nil
		}
		return putJSON(bucket,key,storedCommitCertificate{BlockHash:blockHash,Certificate:append([]byte(nil),certificate...)})
	})
	if err!=nil{p.poisoned=true}
	return err
}

// LoadCommitCertificate returns the stored opaque certificate and its bound block hash.
func (p *BoltLedger) LoadCommitCertificate(height uint64) ([]byte,string,error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err:=p.available();err!=nil{return nil,"",err}
	var record storedCommitCertificate
	err:=p.db.View(func(tx *bolt.Tx)error{
		raw:=tx.Bucket(boltCertificatesBucket).Get(boltHeightKeyBytes(height))
		if raw==nil{return ErrBlockNotFound}
		return json.Unmarshal(raw,&record)
	})
	if err!=nil{return nil,"",err}
	return append([]byte(nil),record.Certificate...),record.BlockHash,nil
}

func (p *BoltLedger) Account(id string) Account {
	p.mu.Lock();defer p.mu.Unlock()
	if p.ledger==nil{return Account{}}
	return p.ledger.Account(id)
}
func (p *BoltLedger) Blocks() []Block {
	p.mu.Lock();defer p.mu.Unlock()
	if p.ledger==nil{return nil}
	return p.ledger.Blocks()
}
func (p *BoltLedger) EconomicStateRoot()string{
	p.mu.Lock();defer p.mu.Unlock()
	if p.ledger==nil{return emptyEconomicStateRoot()}
	return p.ledger.EconomicStateRoot()
}
func (p *BoltLedger) EconomicStateRootForTransactions(transactions []Transaction,height uint64)(string,error){
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return "",err}
	return p.ledger.EconomicStateRootForTransactions(transactions,height)
}
func (p *BoltLedger) EconomicExecutionForTransactions(transactions []Transaction,height uint64)(string,economics.BalanceChanges,error){
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return "",economics.BalanceChanges{},err}
	return p.ledger.EconomicExecutionForTransactions(transactions,height)
}

// ValidatorSetForTransactions returns the deterministic validator set derived
// from the candidate post-block economic state. Keep this method under the same
// lock and availability checks as the other read-only ledger previews.
func (p *BoltLedger) ValidatorSetForTransactions(transactions []Transaction,height uint64)([]GenesisValidator,string,error){
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return nil,"",err}
	return p.ledger.ValidatorSetForTransactions(transactions,height)
}
func (p *BoltLedger) EconomicStateSnapshot()(economics.State,error){
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return economics.State{},err}
	return p.ledger.EconomicStateSnapshot(),nil
}
func (p *BoltLedger) Height() uint64 {
	p.mu.Lock();defer p.mu.Unlock()
	if p.ledger==nil || len(p.ledger.blocks)==0{return 0}
	return p.ledger.blocks[len(p.ledger.blocks)-1].Height
}

func (p *BoltLedger) PreviewStateRoot(block Block) (string,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if err:=p.available();err!=nil{return "",err}
	return p.ledger.PreviewStateRoot(block)
}

func (p *BoltLedger) StateRoot() string {
	p.mu.Lock();defer p.mu.Unlock()
	if p.ledger==nil{return ""}
	return p.ledger.StateRoot()
}
func (p *BoltLedger) BlockByHeight(height uint64)(Block,error) {
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return Block{},err}
	if height>=uint64(len(p.ledger.blocks)){return Block{},ErrBlockNotFound}
	return cloneBlock(p.ledger.blocks[height]),nil
}
func (p *BoltLedger) BlocksRange(from,to uint64)([]Block,error) {
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return nil,err}
	if to<from || to-from>=MaxLedgerQueryRange{return nil,ErrInvalidRange}
	if to>=uint64(len(p.ledger.blocks)){return nil,ErrBlockNotFound}
	out:=make([]Block,0,int(to-from+1))
	for height:=from;height<=to;height++{out=append(out,cloneBlock(p.ledger.blocks[height]))}
	return out,nil
}
func (p *BoltLedger) TransactionByID(id string)(Transaction,TransactionLocation,error) {
	p.mu.Lock();defer p.mu.Unlock()
	if err:=p.available();err!=nil{return Transaction{},TransactionLocation{},err}
	var location TransactionLocation
	err:=p.db.View(func(tx *bolt.Tx)error{
		value:=tx.Bucket(boltTransactionsBucket).Get([]byte(id))
		if value==nil{return ErrTransactionNotFound}
		var e error
		location,e=decodeTransactionLocation(value)
		return e
	})
	if err!=nil{return Transaction{},TransactionLocation{},err}
	if location.Height>=uint64(len(p.ledger.blocks)){return Transaction{},TransactionLocation{},ErrPersistentLedger}
	block:=p.ledger.blocks[location.Height]
	if location.Index<0 || location.Index>=len(block.Transactions){return Transaction{},TransactionLocation{},ErrPersistentLedger}
	return cloneTransactionData(block.Transactions[location.Index]),location,nil
}
func (p *BoltLedger) Close() error {
	p.mu.Lock();defer p.mu.Unlock()
	if p.closed{return nil}
	p.closed=true
	return p.db.Close()
}

func verifyBoltReceipts(tx *bolt.Tx,ledger *Ledger) error {
	bucket:=tx.Bucket(boltReceiptsBucket)
	expected:=0
	for id,receipt:=range ledger.receipts {
		raw:=bucket.Get([]byte(id)); if raw==nil{return ErrPersistentLedger}
		var stored TransactionReceipt
		if err:=json.Unmarshal(raw,&stored);err!=nil || stored!=receipt{return ErrPersistentLedger}
		expected++
	}
	if bucket.Stats().KeyN!=expected{return ErrPersistentLedger}
	return nil
}

func (p *BoltLedger) ReceiptByTxID(id string) (TransactionReceipt,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if err:=p.available();err!=nil{return TransactionReceipt{},err}
	var receipt TransactionReceipt
	err:=p.db.View(func(tx *bolt.Tx)error{
		raw:=tx.Bucket(boltReceiptsBucket).Get([]byte(id))
		if raw==nil{return ErrReceiptNotFound}
		return json.Unmarshal(raw,&receipt)
	})
	return receipt,err
}
func (p *BoltLedger) ReceiptsByBlock(height uint64) ([]TransactionReceipt,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if err:=p.available();err!=nil{return nil,err}
	return p.ledger.ReceiptsByBlock(height)
}
func (p *BoltLedger) ExecutionSummary(height uint64) (ExecutionSummary,error) {
	p.mu.Lock(); defer p.mu.Unlock()
	if err:=p.available();err!=nil{return ExecutionSummary{},err}
	return p.ledger.ExecutionSummary(height)
}

 
func (p *BoltLedger) SupplySummary() (SupplySummary,error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err:=p.available();err!=nil{return SupplySummary{},err}
	return p.ledger.SupplySummary()
}

 
func (p *BoltLedger) AccountProof(id string) (AccountProof,error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err:=p.available();err!=nil{return AccountProof{},err}
	return p.ledger.AccountProof(id)
}
