package core

import (
	"errors"
	"math"

	"github.com/mahehasan69/genesis-core/economics"
)

var (
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrInvalidNonce      = errors.New("invalid transaction nonce")
	ErrNonceOverflow     = errors.New("account nonce overflow")
	ErrInvalidBlock      = errors.New("invalid block")
	ErrTransactionChainMismatch = errors.New("transaction is not bound to this chain")
)

type Account struct {
	Balance uint64
	Nonce   uint64
}

type Ledger struct {
	accounts map[string]Account
	blocks   []Block
	chainID string
	feePolicy FeePolicy
	genesisAllocations map[string]uint64
	receipts map[string]TransactionReceipt
	economicState economics.State
	economicPolicy economics.Policy
}

func NewLedger(genesisAllocations map[string]uint64) *Ledger {
	l := &Ledger{accounts: make(map[string]Account), blocks: make([]Block, 0), receipts: make(map[string]TransactionReceipt), genesisAllocations:cloneAllocations(genesisAllocations), economicState:economics.NewState(), economicPolicy:economics.NoIssuancePolicy()}
	for id, balance := range genesisAllocations {
		l.accounts[id] = Account{Balance: balance}
	}
	genesis := Block{Height: 0, PreviousHash: "", Timestamp: 0, GenesisStateRoot: l.StateRoot(), AccountStateRoot:l.StateRoot(), EconomicStateRoot:func()string{root,_:=l.economicState.Root();return root}()}
	genesis.Hash = genesis.CalculateHash()
	l.blocks = append(l.blocks, genesis)
	return l
}

// NewLedgerForChain creates a ledger that rejects transactions not signed for
// the configured chain identifier.
func validateEconomicPolicyForGenesis(allocations map[string]uint64,policy economics.Policy)error{
	var supply uint64
	for _,amount:=range allocations{
		if math.MaxUint64-supply<amount{return ErrSupplyOverflow}
		supply+=amount
	}
	if err:=policy.Validate(supply);err!=nil{return err}
	return nil
}

// NewLedgerWithEconomicPolicy creates a ledger whose canonical staking rules
// are fixed by the supplied network policy.
func NewLedgerWithEconomicPolicy(genesisAllocations map[string]uint64, policy economics.Policy) (*Ledger,error) {
	return newLedgerWithEconomicPolicy("",genesisAllocations,policy)
}

// NewLedgerForChainWithEconomicPolicy creates a chain-bound ledger with the
// exact economic policy committed by the network genesis fingerprint.
func NewLedgerForChainWithEconomicPolicy(chainID string,genesisAllocations map[string]uint64,policy economics.Policy) (*Ledger,error) {
	return NewLedgerForChainWithEconomicPolicyAndValidators(chainID,genesisAllocations,policy,nil)
}

// NewLedgerForChainWithEconomicPolicyAndValidators also commits the initial validator-set fingerprint in the genesis block header.
func NewLedgerForChainWithEconomicPolicyAndValidators(chainID string,genesisAllocations map[string]uint64,policy economics.Policy,validators []GenesisValidator)(*Ledger,error){
	if chainID==""||len(chainID)>256{return nil,ErrInvalidGenesisConfig}
	return newLedgerWithEconomicPolicyAndValidators(chainID,genesisAllocations,policy,validators)
}

func newLedgerWithEconomicPolicy(chainID string,genesisAllocations map[string]uint64,policy economics.Policy)(*Ledger,error){return newLedgerWithEconomicPolicyAndValidators(chainID,genesisAllocations,policy,nil)}

func newLedgerWithEconomicPolicyAndValidators(chainID string,genesisAllocations map[string]uint64,policy economics.Policy,validators []GenesisValidator)(*Ledger,error) {
	if err:=validateEconomicPolicyForGenesis(genesisAllocations,policy);err!=nil{return nil,err}
	ledger:=NewLedger(genesisAllocations)
	if len(validators)>0{fingerprint,err:=CalculateValidatorSetFingerprint(validators);if err!=nil{return nil,err};genesis:=ledger.blocks[0];genesis.NextValidatorSetFingerprint=fingerprint;genesis.Hash=genesis.CalculateHash();ledger.blocks[0]=genesis}
	ledger.chainID=chainID
	ledger.economicPolicy=policy
	if chainID!=""{ledger.feePolicy=DefaultFeePolicy()}
	return ledger,nil
}

func NewLedgerForChain(chainID string, genesisAllocations map[string]uint64) (*Ledger, error) {
	return NewLedgerForChainWithEconomicPolicy(chainID,genesisAllocations,economics.NoIssuancePolicy())
}

// Height returns the current canonical block height. A fresh ledger is at genesis height 0.
func (l *Ledger) EconomicStateRoot()string{
	if l==nil||len(l.blocks)==0{return emptyEconomicStateRoot()}
	return l.blocks[len(l.blocks)-1].Header().EconomicStateRoot
}

func (l *Ledger) validatorSetFingerprintAtHeight(height uint64)string{
	if height==0||height>uint64(len(l.blocks)){return ""}
	for index:=int(height)-1;index>=0;index--{
		if fingerprint:=l.blocks[index].NextValidatorSetFingerprint;fingerprint!=""{return fingerprint}
	}
	return ""
}

func (l *Ledger) Height() uint64 {
	if l == nil || len(l.blocks) == 0 {
		return 0
	}
	return l.blocks[len(l.blocks)-1].Height
}

func (l *Ledger) Account(id string) Account {
	return l.accounts[id]
}

func (l *Ledger) Blocks() []Block {
	out := make([]Block, len(l.blocks))
	for i, block := range l.blocks {
		out[i] = cloneBlockData(block)
	}
	return out
}

// PreviewStateRoot deterministically computes the post-block account root without mutating the ledger.
func (l *Ledger) PreviewStateRoot(block Block) (string,error) {
	if l==nil { return "",ErrInvalidBlock }
	preview:=cloneLedger(l)
	block.AccountStateRoot=""
	block.Hash=block.CalculateHash()
	if err:=preview.applyBlock(block,false);err!=nil{return "",err}
	return preview.StateRoot(),nil
}

// ValidateBlock runs the exact canonical state-transition checks on a private
// ledger copy without mutating the live ledger.
func (l *Ledger) ValidateBlock(block Block) error {
	if l==nil{return ErrInvalidBlock}
	return cloneLedger(l).ApplyBlock(block)
}

// ApplyBlock validates a complete state transition before publishing any
// account, receipt, or block changes. All storage backends replay this path.
func (l *Ledger) ApplyBlock(block Block) error { return l.applyBlock(block,true) }

// applyBlock can preview a transition before its state root is inserted into the block hash.
func (l *Ledger) applyBlock(block Block, enforceAccountRoot bool) error {
	if len(l.blocks) == 0 || uint64(len(block.Transactions)) > uint64(^uint32(0)) || !block.VerifyHash() {
		return ErrInvalidBlock
	}
	last := l.blocks[len(l.blocks)-1]
	if last.Height == ^uint64(0) || block.Height != last.Height+1 || block.PreviousHash != last.Hash {
		return ErrInvalidBlock
	}
	if block.Timestamp < 0 || block.Timestamp < last.Timestamp {
		return ErrInvalidBlockTimestamp
	}
	currentEconomicRoot,economicRootErr:=l.economicState.Root()
	if economicRootErr!=nil||currentEconomicRoot!=last.Header().EconomicStateRoot{return ErrInvalidBlock}
	if block.BaseFeePerUnit != l.feePolicy.BaseFeePerUnit { return ErrInvalidBlock }

	next := make(map[string]Account, len(l.accounts))
	for id, account := range l.accounts {
		next[id] = account
	}
	newReceipts := make(map[string]TransactionReceipt, len(block.Transactions))
	orderedReceipts := make([]TransactionReceipt,0,len(block.Transactions))
	for index, tx := range block.Transactions {
		if err := tx.Verify(); err != nil { return err }
		if tx.Action > ActionUnjail { return ErrUnsupportedTransactionAction }
		if tx.Action != ActionTransfer && (l.chainID=="" || (tx.Version!=TransactionVersionEconomic && tx.Version!=TransactionVersionGovernance && tx.Version!=TransactionVersionEvidence)) { return ErrUnsupportedTransactionAction }
		if l.chainID != "" && ((tx.Version != TransactionVersionChainBound && tx.Version != TransactionVersionEconomic && tx.Version != TransactionVersionGovernance && tx.Version != TransactionVersionEvidence) || tx.ChainID != l.chainID) {
			return ErrTransactionChainMismatch
		}
		id := tx.ID()
		if _, exists := l.receipts[id]; exists {
			return ErrDuplicateStoredTransaction
		}
		if _, exists := newReceipts[id]; exists {
			return ErrDuplicateStoredTransaction
		}
		senderID := AccountID(tx.Sender)
		recipientID := AccountID(tx.Recipient)
		sender := next[senderID]
		recipient := next[recipientID]
		self := tx.Action==ActionTransfer && senderID == recipientID
		if sender.Nonce == ^uint64(0) {
			return ErrNonceOverflow
		}
		if tx.Nonce != sender.Nonce+1 {
			return ErrInvalidNonce
		}
		units := EstimateResourceUnits(tx)
		quote := FeeQuote{ResourceUnits:units}
		if l.chainID != "" {
			var feeErr error
			quote, feeErr = l.feePolicy.Quote(tx, units)
			if feeErr != nil { return feeErr }
		}
		totalDebit := quote.EstimatedFee
		if tx.Action==ActionTransfer&&!self {
			if math.MaxUint64-totalDebit < tx.Amount { return ErrFeeOverflow }
			totalDebit += tx.Amount
		}
		if sender.Nonce == math.MaxUint64 { return ErrNonceOverflow }
		if sender.Balance < totalDebit { return ErrInsufficientFunds }
		if tx.Action==ActionTransfer && !self && math.MaxUint64-recipient.Balance < tx.Amount { return ErrInvalidAmount }
		producerID := AccountID(block.ProducerPublicKey)
		if quote.PriorityFee > 0 && len(block.ProducerPublicKey) != 32 { return ErrInvalidBlock }
		producer := next[producerID]
		if quote.PriorityFee > 0 {
			if tx.Action==ActionTransfer && producerID == recipientID && !self {
				if math.MaxUint64-recipient.Balance < tx.Amount || math.MaxUint64-(recipient.Balance+tx.Amount) < quote.PriorityFee { return ErrFeeOverflow }
			} else if producerID != senderID && math.MaxUint64-producer.Balance < quote.PriorityFee { return ErrFeeOverflow }
		}

		receipt := TransactionReceipt{
			TransactionID: id, BlockHeight: block.Height, TransactionIndex: uint32(index),
			Status: ReceiptStatusSuccess, Code: ReceiptCodeApplied, Sender: senderID,
			Recipient: recipientID, Amount: tx.Amount, ResourceUnits: units,
			FeeCharged: quote.EstimatedFee, BaseFeeBurned: quote.BaseFeePerUnit * units, PriorityFeePaid: quote.PriorityFee,
			SenderBalanceBefore: sender.Balance, SenderBalanceAfter: sender.Balance,
			RecipientBalanceBefore: func()uint64{if tx.Action==ActionTransfer{return recipient.Balance};return 0}(), RecipientBalanceAfter: func()uint64{if tx.Action==ActionTransfer{return recipient.Balance};return 0}(),
		}
		if self { receipt.Code = ReceiptCodeSelfTransfer } else if tx.Action==ActionBond { receipt.Code=ReceiptCodeBond } else if tx.Action==ActionUnbond { receipt.Code=ReceiptCodeUnbond } else if tx.Action==ActionWithdraw { receipt.Code=ReceiptCodeWithdraw } else if tx.Action==ActionSetCommission { receipt.Code=ReceiptCodeSetCommission } else if tx.Action==ActionUnjail { receipt.Code=ReceiptCodeUnjail } else if tx.Action==ActionSubmitProposal { receipt.Code=ReceiptCodeProposal } else if tx.Action==ActionVote { receipt.Code=ReceiptCodeVote } else if tx.Action==ActionReportDoubleSign { receipt.Code=ReceiptCodeDoubleSignEvidence }
		sender.Balance -= totalDebit
		sender.Nonce = tx.Nonce
		if tx.Action==ActionTransfer && !self { recipient.Balance += tx.Amount }
		if quote.PriorityFee > 0 {
			if producerID == senderID { sender.Balance += quote.PriorityFee } else if tx.Action==ActionTransfer && producerID == recipientID && !self { recipient.Balance += quote.PriorityFee } else { producer.Balance += quote.PriorityFee; next[producerID] = producer }
		}
		receipt.SenderBalanceAfter = sender.Balance
		if self { receipt.RecipientBalanceAfter = sender.Balance } else if tx.Action==ActionTransfer { receipt.RecipientBalanceAfter = recipient.Balance }
		next[senderID] = sender
		if tx.Action==ActionTransfer && !self { next[recipientID] = recipient }
		newReceipts[id] = receipt
		orderedReceipts=append(orderedReceipts,receipt)
	}
	nextEconomic,changes,economicErr:=l.economicTransitionForTransactions(block.Transactions,block.Height)
	if economicErr!=nil{return economicErr}
	if err:=applyEconomicBalanceChanges(next,changes);err!=nil{return err}
	economicRoot,rootErr:=nextEconomic.Root()
	if rootErr!=nil||block.Header().EconomicStateRoot!=economicRoot{return ErrInvalidBlock}
	_,expectedValidatorFingerprint,validatorErr:=validatorSetFromEconomicState(nextEconomic,l.economicPolicy)
	if validatorErr!=nil{return validatorErr}
	if expectedValidatorFingerprint!=""&&block.NextValidatorSetFingerprint!=expectedValidatorFingerprint{return ErrInvalidBlock}
	for index,tx:=range block.Transactions{
		id:=tx.ID()
		receipt:=newReceipts[id]
		if tx.Action!=ActionTransfer||economicChangesAffect(changes,receipt.Sender){receipt.SenderBalanceAfter=next[receipt.Sender].Balance}
		if tx.Action==ActionTransfer&&economicChangesAffect(changes,receipt.Recipient){receipt.RecipientBalanceAfter=next[receipt.Recipient].Balance}
		orderedReceipts[index]=receipt
		newReceipts[id]=receipt
	}
	if enforceAccountRoot && (l.chainID!="" || block.AccountStateRoot!="") && block.AccountStateRoot!=accountMerkleRoot(next) { return ErrInvalidBlock }
	if len(block.Receipts)>0 || l.chainID!="" {
		if len(block.Receipts)!=len(orderedReceipts) { return ErrInvalidBlock }
		for i,receipt:=range orderedReceipts { if block.Receipts[i]!=receipt { return ErrInvalidBlock } }
	}

	l.accounts = next
	l.economicState=nextEconomic
	for id, receipt := range newReceipts {
		l.receipts[id] = receipt
	}
	l.blocks = append(l.blocks, cloneBlockData(block))
	return nil
}

// BlockByHeight returns a defensive copy of a canonical block.
func (l *Ledger) BlockByHeight(height uint64) (Block, error) {
	if height >= uint64(len(l.blocks)) { return Block{}, ErrBlockNotFound }
	return cloneBlockData(l.blocks[height]), nil
}

// BlocksRange returns an inclusive, bounded canonical block range.
func (l *Ledger) BlocksRange(from, to uint64) ([]Block, error) {
	if to < from || to-from >= MaxLedgerQueryRange { return nil, ErrInvalidRange }
	if to >= uint64(len(l.blocks)) { return nil, ErrBlockNotFound }
	out := make([]Block, 0, int(to-from+1))
	for height:=from; height<=to; height++ { out=append(out, cloneBlockData(l.blocks[height])) }
	return out,nil
}

// TransactionByID searches canonical history and returns a defensive copy.
func (l *Ledger) TransactionByID(id string) (Transaction, TransactionLocation, error) {
	for _, block := range l.blocks {
		for index, tx := range block.Transactions {
			if tx.ID()==id { return cloneTransactionData(tx), TransactionLocation{Height:block.Height,Index:index},nil }
		}
	}
	return Transaction{},TransactionLocation{},ErrTransactionNotFound
}

// ApplyBlocks validates a contiguous batch against a private copy and
// publishes it only when every block succeeds.
func (l *Ledger) ApplyBlocks(blocks []Block) error {
	if len(blocks)==0 { return ErrInvalidBlock }
	next := cloneLedger(l)
	for _, block := range blocks {
		if err := next.ApplyBlock(cloneBlockData(block)); err != nil { return err }
	}
	l.accounts = next.accounts
	l.blocks = next.blocks
	l.receipts = next.receipts
	l.economicState=next.economicState
	l.economicPolicy=next.economicPolicy
	return nil
}

func cloneTransactionData(tx Transaction) Transaction {
	tx.Sender = append([]byte(nil), tx.Sender...)
	tx.Recipient = append([]byte(nil), tx.Recipient...)
	tx.Signature = append([]byte(nil), tx.Signature...)
	tx.Payload = append([]byte(nil), tx.Payload...)
	return tx
}

func cloneBlockData(block Block) Block {
	txs := make([]Transaction, len(block.Transactions))
	for i, tx := range block.Transactions {
		txs[i] = cloneTransactionData(tx)
	}
	block.Transactions = txs
	block.Receipts = append([]TransactionReceipt(nil),block.Receipts...)
	return block
}
