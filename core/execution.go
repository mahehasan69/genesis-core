package core

import (
	"errors"
	"math"
)

var (
	ErrReceiptNotFound = errors.New("transaction receipt not found")
	ErrExecutionSummaryNotFound = errors.New("block execution summary not found")
)

const (
	ReceiptStatusSuccess = "success"
	ReceiptCodeApplied = "APPLIED"
	ReceiptCodeSelfTransfer = "SELF_TRANSFER"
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
	ReceiptRoot string `json:"receipt_root"`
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
	ids:=make([]byte,0,len(receipts)*64)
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
		ids=append(ids,[]byte(receipt.TransactionID)...)
		ids=append(ids,0)
		ids=append(ids,[]byte(receipt.Code)...)
		ids=append(ids,0)
	}
	summary.ReceiptRoot=hashBytes(append([]byte("GENESIS-RECEIPTS-v1"),ids...))
	return summary,nil
}

func EstimateResourceUnits(tx Transaction) uint64 {
	return executionUnits(AccountID(tx.Sender)==AccountID(tx.Recipient))
}
