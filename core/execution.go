package core

import (
	"errors"
	"math"

	"github.com/mahehasan69/genesis-core/economics"
)

var (
	ErrReceiptNotFound = errors.New("transaction receipt not found")
	ErrExecutionSummaryNotFound = errors.New("block execution summary not found")
)

const (
	ReceiptStatusSuccess = "success"
	ReceiptCodeApplied = "APPLIED"
	ReceiptCodeSelfTransfer = "SELF_TRANSFER"
	ReceiptCodeBond = "STAKE_BOND"
	ReceiptCodeUnbond = "STAKE_UNBOND"
	ReceiptCodeWithdraw = "STAKE_WITHDRAW"
	ReceiptCodeSetCommission = "STAKE_SET_COMMISSION"
	ReceiptCodeUnjail = "STAKE_UNJAIL"
	ReceiptCodeProposal = "GOVERNANCE_PROPOSAL"
	ReceiptCodeVote = "GOVERNANCE_VOTE"
	ReceiptCodeDoubleSignEvidence = "DOUBLE_SIGN_EVIDENCE"
	ExecutionBaseUnits uint64 = 10
	ExecutionSignatureUnits uint64 = 50
	ExecutionTransferUnits uint64 = 20
	ExecutionSelfTransferUnits uint64 = 5
)

type TransactionReceipt struct {
	TransactionID string `json:"transaction_id"`
	BlockHeight uint64 `json:"block_height"`
	TransactionIndex uint32 `json:"transaction_index"`
	Status string `json:"status"`
	Code string `json:"code"`
	Sender string `json:"sender"`
	Recipient string `json:"recipient"`
	Amount uint64 `json:"amount"`
	ResourceUnits uint64 `json:"resource_units"`
	SenderBalanceBefore uint64 `json:"sender_balance_before"`
	SenderBalanceAfter uint64 `json:"sender_balance_after"`
	RecipientBalanceBefore uint64 `json:"recipient_balance_before"`
	RecipientBalanceAfter uint64 `json:"recipient_balance_after"`
	FeeCharged uint64 `json:"fee_charged"`
	BaseFeeBurned uint64 `json:"base_fee_burned"`
	PriorityFeePaid uint64 `json:"priority_fee_paid"`
}

type ExecutionSummary struct {
	BlockHeight uint64 `json:"block_height"`
	BlockHash string `json:"block_hash"`
	TransactionCount uint32 `json:"transaction_count"`
	SuccessCount uint32 `json:"success_count"`
	FailedCount uint32 `json:"failed_count"`
	TotalResourceUnits uint64 `json:"total_resource_units"`
	TotalTransferred uint64 `json:"total_transferred"`
	TotalFeesCharged uint64 `json:"total_fees_charged"`
	TotalBaseFeeBurned uint64 `json:"total_base_fee_burned"`
	TotalPriorityFees uint64 `json:"total_priority_fees"`
	BlockRewardMinted uint64 `json:"block_reward_minted"`
	ReceiptRoot string `json:"receipt_root"`
}

var (
	ErrSupplyOverflow = errors.New("token supply arithmetic overflow")
	ErrSupplyInvariant = errors.New("token supply invariant violated")
)

// SupplySummary reconciles liquid, bonded, unbonding, community, minted and burned compartments.
type SupplySummary struct {
	InitialSupply uint64 `json:"initial_supply"`
	CirculatingSupply uint64 `json:"circulating_supply"`
	BurnedSupply uint64 `json:"burned_supply"`
	MintedSupply uint64 `json:"minted_supply"`
	BondedSupply uint64 `json:"bonded_supply"`
	UnbondingSupply uint64 `json:"unbonding_supply"`
	CommunityPool uint64 `json:"community_pool"`
	InvariantValid bool `json:"invariant_valid"`
}

func (l *Ledger) SupplySummary() (SupplySummary, error) {
	var summary SupplySummary
	for _, balance := range l.genesisAllocations {
		if math.MaxUint64-summary.InitialSupply < balance { return SupplySummary{}, ErrSupplyOverflow }
		summary.InitialSupply += balance
	}
	var liquid uint64
	for _, account := range l.accounts {
		if math.MaxUint64-liquid < account.Balance { return SupplySummary{}, ErrSupplyOverflow }
		liquid += account.Balance
	}
	for _, receipt := range l.receipts {
		if math.MaxUint64-summary.BurnedSupply < receipt.BaseFeeBurned { return SupplySummary{}, ErrSupplyOverflow }
		summary.BurnedSupply += receipt.BaseFeeBurned
	}
	var err error
	summary.BondedSupply,err=l.economicState.TotalBonded();if err!=nil{return SupplySummary{},ErrSupplyOverflow}
	summary.UnbondingSupply,err=l.economicState.TotalUnbonding();if err!=nil{return SupplySummary{},ErrSupplyOverflow}
	summary.MintedSupply=l.economicState.MintedSupply
	summary.CommunityPool=l.economicState.CommunityPool
	if math.MaxUint64-summary.BurnedSupply<l.economicState.BurnedSupply{return SupplySummary{},ErrSupplyOverflow}
	summary.BurnedSupply+=l.economicState.BurnedSupply
	if math.MaxUint64-liquid<summary.BondedSupply||math.MaxUint64-(liquid+summary.BondedSupply)<summary.UnbondingSupply{return SupplySummary{},ErrSupplyOverflow}
	summary.CirculatingSupply=liquid+summary.BondedSupply+summary.UnbondingSupply
	if math.MaxUint64-summary.CirculatingSupply<summary.CommunityPool{return SupplySummary{},ErrSupplyOverflow}
	summary.CirculatingSupply+=summary.CommunityPool
	if err=economics.CheckEconomicSupply(summary.InitialSupply,summary.MintedSupply,summary.BurnedSupply,liquid,
		summary.BondedSupply,summary.UnbondingSupply,summary.CommunityPool,l.economicPolicy.MaxSupply);err!=nil{
		if err==economics.ErrArithmeticOverflow{return SupplySummary{},ErrSupplyOverflow}
		return summary,ErrSupplyInvariant
	}
	summary.InvariantValid=true
	return summary,nil
}

func executionUnits(selfTransfer bool) uint64 {
	units:=ExecutionBaseUnits+ExecutionSignatureUnits
	if selfTransfer { return units+ExecutionSelfTransferUnits }
	return units+ExecutionTransferUnits
}

func validateExecutionArithmetic(sender,recipient Account,amount uint64,selfTransfer bool) error {
	if sender.Nonce==math.MaxUint64 { return ErrNonceOverflow }
	if sender.Balance<amount { return ErrInsufficientFunds }
	if !selfTransfer && math.MaxUint64-recipient.Balance<amount { return ErrInvalidAmount }
	return nil
}

func (l *Ledger) ReceiptByTxID(id string) (TransactionReceipt,error) {
	receipt,ok:=l.receipts[id]
	if !ok { return TransactionReceipt{},ErrReceiptNotFound }
	return receipt,nil
}

func (l *Ledger) ReceiptsByBlock(height uint64) ([]TransactionReceipt,error) {
	if height>=uint64(len(l.blocks)) { return nil,ErrExecutionSummaryNotFound }
	block:=l.blocks[height]
	out:=make([]TransactionReceipt,0,len(block.Transactions))
	for _,tx:=range block.Transactions {
		receipt,ok:=l.receipts[tx.ID()]
		if !ok { return nil,ErrPersistentLedger }
		out=append(out,receipt)
	}
	return out,nil
}

func (l *Ledger) ExecutionSummary(height uint64) (ExecutionSummary,error) {
	if height>=uint64(len(l.blocks)) { return ExecutionSummary{},ErrExecutionSummaryNotFound }
	block:=l.blocks[height]
	receipts,err:=l.ReceiptsByBlock(height)
	if err!=nil { return ExecutionSummary{},err }
	summary:=ExecutionSummary{BlockHeight:height,BlockHash:block.Hash,TransactionCount:uint32(len(receipts))}
	if height>0 { summary.BlockRewardMinted=l.economicPolicy.BlockReward }
	for _,receipt:=range receipts {
		summary.SuccessCount++
		if math.MaxUint64-summary.TotalResourceUnits<receipt.ResourceUnits { return ExecutionSummary{},ErrInvalidBlock }
		summary.TotalResourceUnits+=receipt.ResourceUnits
		if receipt.Code==ReceiptCodeApplied {
			if math.MaxUint64-summary.TotalTransferred<receipt.Amount { return ExecutionSummary{},ErrInvalidBlock }
			summary.TotalTransferred+=receipt.Amount
		}
		if math.MaxUint64-summary.TotalFeesCharged<receipt.FeeCharged || math.MaxUint64-summary.TotalBaseFeeBurned<receipt.BaseFeeBurned || math.MaxUint64-summary.TotalPriorityFees<receipt.PriorityFeePaid { return ExecutionSummary{},ErrInvalidBlock }
		summary.TotalFeesCharged+=receipt.FeeCharged
		summary.TotalBaseFeeBurned+=receipt.BaseFeeBurned
		summary.TotalPriorityFees+=receipt.PriorityFeePaid
	}
	summary.ReceiptRoot=block.Header().ReceiptRoot
	return summary,nil
}

func EstimateResourceUnits(tx Transaction) uint64 {
	if tx.Action == ActionSubmitProposal { return 100+uint64((len(tx.Payload)+31)/32) }
	if tx.Action == ActionVote { return 80 }
	if tx.Action != ActionTransfer { return executionUnits(false) }
	return executionUnits(tx.Action==ActionTransfer&&AccountID(tx.Sender)==AccountID(tx.Recipient))
}
