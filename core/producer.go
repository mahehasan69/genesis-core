package core

import (
	"encoding/json"
	"errors"
	"math"
)

var (
	ErrInvalidBlockTimestamp = errors.New("block timestamp must be non-negative and non-decreasing")
	ErrBlockProductionLimit = errors.New("block production limit exceeded")
	ErrBlockProductionNonce = errors.New("block transactions must use contiguous sender nonces")
)

type BlockProductionLimits struct {
	MaxTransactions int
	MaxResourceUnits uint64
	MaxEncodedBytes int
}

type BlockProducer struct {
	Ledger LedgerStore
	ChainID string
	ProducerPublicKey []byte
	NextValidatorSetFingerprint string
	FeePolicy FeePolicy
	Limits BlockProductionLimits
}

// Produce builds a candidate block against the current canonical tip. It does
// not commit the block; callers must submit it to the ledger after consensus.
func (p BlockProducer) Produce(transactions []Transaction, timestamp int64) (Block,error) {
	if p.Ledger==nil { return Block{},errors.New("ledger is required") }
	if timestamp<0 { return Block{},ErrInvalidBlockTimestamp }
	if p.NextValidatorSetFingerprint!="" && !validHashString(p.NextValidatorSetFingerprint) { return Block{},ErrInvalidBlock }
	height:=p.Ledger.Height()
	if height==math.MaxUint64 { return Block{},ErrInvalidBlock }
	previous,err:=p.Ledger.BlockByHeight(height)
	if err!=nil { return Block{},err }
	if timestamp<previous.Timestamp { return Block{},ErrInvalidBlockTimestamp }
	economicRoot,economicChanges,err:=p.Ledger.EconomicExecutionForTransactions(transactions,height+1)
	if err!=nil{return Block{},err}
	nextValidatorSetFingerprint:=p.NextValidatorSetFingerprint
	_,derivedFingerprint,err:=p.Ledger.ValidatorSetForTransactions(transactions,height+1)
	if err!=nil{return Block{},err}
	if derivedFingerprint!=""{
		if nextValidatorSetFingerprint!=""&&nextValidatorSetFingerprint!=derivedFingerprint{return Block{},ErrInvalidBlock}
		nextValidatorSetFingerprint=derivedFingerprint
	}
	if p.Limits.MaxTransactions>0 && len(transactions)>p.Limits.MaxTransactions { return Block{},ErrBlockProductionLimit }
	accounts:=make(map[string]Account)
	loaded:=make(map[string]bool)
	seen:=make(map[string]bool,len(transactions))
	var totalUnits uint64
	receipts:=make([]TransactionReceipt,0,len(transactions))
	totalBytes:=0
	for _,tx:=range transactions {
		if err:=tx.Verify();err!=nil{return Block{},err}
		if tx.Action>ActionUnjail{return Block{},ErrUnsupportedTransactionAction}
		if tx.Action!=ActionTransfer&&(((tx.Action<=ActionSetCommission||tx.Action==ActionUnjail)&&tx.Version!=TransactionVersionEconomic)||((tx.Action==ActionSubmitProposal||tx.Action==ActionVote)&&tx.Version!=TransactionVersionGovernance)||(tx.Action==ActionReportDoubleSign&&tx.Version!=TransactionVersionEvidence)||p.ChainID==""){return Block{},ErrUnsupportedTransactionAction}
		if p.ChainID != "" && ((tx.Version != TransactionVersionChainBound && tx.Version != TransactionVersionEconomic && tx.Version != TransactionVersionGovernance && tx.Version != TransactionVersionEvidence) || tx.ChainID != p.ChainID) {
			return Block{}, ErrTransactionChainMismatch
		}
		id:=tx.ID()
		if seen[id] { return Block{},ErrDuplicateStoredTransaction }
		seen[id]=true
		senderID:=AccountID(tx.Sender)
		if !loaded[senderID] { accounts[senderID]=p.Ledger.Account(senderID);loaded[senderID]=true }
		sender:=accounts[senderID]
		if sender.Nonce==math.MaxUint64 || tx.Nonce!=sender.Nonce+1 { return Block{},ErrBlockProductionNonce }
		recipientID:=AccountID(tx.Recipient)
		if !loaded[recipientID] { accounts[recipientID]=p.Ledger.Account(recipientID);loaded[recipientID]=true }
		recipient:=accounts[recipientID]
		self:=tx.Action==ActionTransfer&&senderID==recipientID
		units:=EstimateResourceUnits(tx)
		quote:=FeeQuote{ResourceUnits:units}
		if p.ChainID!="" { quote,err=p.FeePolicy.Quote(tx,units);if err!=nil{return Block{},err} }
		totalDebit:=quote.EstimatedFee
		if tx.Action==ActionTransfer&&!self { if math.MaxUint64-totalDebit<tx.Amount{return Block{},ErrFeeOverflow};totalDebit+=tx.Amount }
		if sender.Balance<totalDebit{return Block{},ErrInsufficientFunds}
		if tx.Action==ActionTransfer&&!self&&math.MaxUint64-recipient.Balance<tx.Amount{return Block{},ErrInvalidAmount}
		producerID:=AccountID(p.ProducerPublicKey)
		if quote.PriorityFee>0 && len(p.ProducerPublicKey)!=32{return Block{},ErrInvalidBlock}
		if quote.PriorityFee>0&&producerID!=senderID&&!(tx.Action==ActionTransfer&&producerID==recipientID&&!self)&&!loaded[producerID]{
			accounts[producerID]=p.Ledger.Account(producerID)
			loaded[producerID]=true
		}
		producer:=accounts[producerID]
		if quote.PriorityFee>0 {
			if tx.Action==ActionTransfer&&producerID==recipientID&&!self {
				if math.MaxUint64-recipient.Balance<tx.Amount || math.MaxUint64-(recipient.Balance+tx.Amount)<quote.PriorityFee{return Block{},ErrFeeOverflow}
			} else if producerID!=senderID && math.MaxUint64-producer.Balance<quote.PriorityFee{return Block{},ErrFeeOverflow}
		}
		if math.MaxUint64-totalUnits<units{return Block{},ErrBlockProductionLimit}
		totalUnits+=units
		encoded,err:=json.Marshal(tx);if err!=nil{return Block{},err}
		if len(encoded)>math.MaxInt-totalBytes{return Block{},ErrBlockProductionLimit}
		totalBytes+=len(encoded)
		receipt:=TransactionReceipt{
			TransactionID:id,BlockHeight:height+1,TransactionIndex:uint32(len(receipts)),
			Status:ReceiptStatusSuccess,Code:ReceiptCodeApplied,Sender:senderID,Recipient:recipientID,
			Amount:tx.Amount,ResourceUnits:units,FeeCharged:quote.EstimatedFee,
			BaseFeeBurned:quote.BaseFeePerUnit*units,PriorityFeePaid:quote.PriorityFee,
			SenderBalanceBefore:sender.Balance,SenderBalanceAfter:sender.Balance,
			RecipientBalanceBefore:func()uint64{if tx.Action==ActionTransfer{return recipient.Balance};return 0}(),RecipientBalanceAfter:func()uint64{if tx.Action==ActionTransfer{return recipient.Balance};return 0}(),
		}
		if self { receipt.Code=ReceiptCodeSelfTransfer } else if tx.Action==ActionBond { receipt.Code=ReceiptCodeBond } else if tx.Action==ActionUnbond { receipt.Code=ReceiptCodeUnbond } else if tx.Action==ActionWithdraw { receipt.Code=ReceiptCodeWithdraw } else if tx.Action==ActionSetCommission { receipt.Code=ReceiptCodeSetCommission } else if tx.Action==ActionUnjail { receipt.Code=ReceiptCodeUnjail } else if tx.Action==ActionSubmitProposal { receipt.Code=ReceiptCodeProposal } else if tx.Action==ActionVote { receipt.Code=ReceiptCodeVote } else if tx.Action==ActionReportDoubleSign { receipt.Code=ReceiptCodeDoubleSignEvidence }
		sender.Balance-=totalDebit
		sender.Nonce=tx.Nonce
		if tx.Action==ActionTransfer&&!self { recipient.Balance+=tx.Amount }
				if quote.PriorityFee>0 {
			if producerID==senderID { sender.Balance+=quote.PriorityFee } else if tx.Action==ActionTransfer&&producerID==recipientID&&!self { recipient.Balance+=quote.PriorityFee } else { producer.Balance+=quote.PriorityFee;accounts[producerID]=producer }
		}
		if tx.Action==ActionTransfer&&!self { accounts[recipientID]=recipient }
		receipt.SenderBalanceAfter=sender.Balance
		if self { receipt.RecipientBalanceAfter=sender.Balance } else if tx.Action==ActionTransfer { receipt.RecipientBalanceAfter=recipient.Balance }
		receipts=append(receipts,receipt)
		accounts[senderID]=sender
	}
	for owner:=range economicChanges.Debits { if !loaded[owner] { accounts[owner]=p.Ledger.Account(owner);loaded[owner]=true } }
	for owner:=range economicChanges.Credits { if !loaded[owner] { accounts[owner]=p.Ledger.Account(owner);loaded[owner]=true } }
	if err:=applyEconomicBalanceChanges(accounts,economicChanges);err!=nil{return Block{},err}
	for index,tx:=range transactions {
		receipt:=receipts[index]
		if tx.Action!=ActionTransfer||economicChangesAffect(economicChanges,receipt.Sender){receipt.SenderBalanceAfter=accounts[receipt.Sender].Balance}
		if tx.Action==ActionTransfer&&economicChangesAffect(economicChanges,receipt.Recipient){receipt.RecipientBalanceAfter=accounts[receipt.Recipient].Balance}
		receipts[index]=receipt
	}
	if p.Limits.MaxResourceUnits>0 && totalUnits>p.Limits.MaxResourceUnits{return Block{},ErrBlockProductionLimit}
	if p.Limits.MaxEncodedBytes>0 && totalBytes>p.Limits.MaxEncodedBytes{return Block{},ErrBlockProductionLimit}
	block:=Block{Height:height+1,PreviousHash:previous.Hash,Timestamp:timestamp,Transactions:make([]Transaction,len(transactions)),ProducerPublicKey:append([]byte(nil),p.ProducerPublicKey...),BaseFeePerUnit:p.FeePolicy.BaseFeePerUnit,NextValidatorSetFingerprint:nextValidatorSetFingerprint,EconomicStateRoot:economicRoot,Receipts:receipts}
	for i,tx:=range transactions { block.Transactions[i]=cloneTransactionData(tx) }
	root,previewErr:=p.Ledger.PreviewStateRoot(block)
	if previewErr!=nil{return Block{},previewErr}
	block.AccountStateRoot=root
	block.Hash=block.CalculateHash()
	return block,nil
}
