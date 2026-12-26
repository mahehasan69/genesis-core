package core

import (
	"errors"
	"math"
)

var (
	ErrFeeAwareRequired = errors.New("fee-aware transaction required")
	ErrFeeBelowBase = errors.New("transaction fee cap is below base fee")
	ErrFeeLimitExceeded = errors.New("transaction fee limit exceeded")
	ErrFeeOverflow = errors.New("transaction fee arithmetic overflow")
)

type FeePolicy struct {
	BaseFeePerUnit uint64 `json:"base_fee_per_unit"`
	MaxFeePerUnit uint64 `json:"max_fee_per_unit"`
	MaxTipPerUnit uint64 `json:"max_tip_per_unit"`
	MaxTotalFee uint64 `json:"max_total_fee"`
	RequireFeeAware bool `json:"require_fee_aware"`
}

type FeeQuote struct {
	ResourceUnits uint64 `json:"resource_units"`
	BaseFeePerUnit uint64 `json:"base_fee_per_unit"`
	FeeCapPerUnit uint64 `json:"fee_cap_per_unit"`
	TipPerUnit uint64 `json:"tip_per_unit"`
	EffectiveFeePerUnit uint64 `json:"effective_fee_per_unit"`
	MaximumFee uint64 `json:"maximum_fee"`
	EstimatedFee uint64 `json:"estimated_fee"`
	PriorityFee uint64 `json:"priority_fee"`
}

func multiplyFee(rate, units uint64) (uint64,error) {
	if units!=0 && rate>math.MaxUint64/units { return 0,ErrFeeOverflow }
	return rate*units,nil
}

func (p FeePolicy) Quote(tx Transaction, resourceUnits uint64) (FeeQuote,error) {
	if err:=tx.Verify();err!=nil{return FeeQuote{},err}
	if tx.Action>ActionReportDoubleSign || (tx.Action!=ActionTransfer && tx.Version!=TransactionVersionEconomic && tx.Version!=TransactionVersionGovernance && tx.Version!=TransactionVersionEvidence) { return FeeQuote{},ErrUnsupportedTransactionAction }
	if tx.Version==TransactionVersionLegacy {
		if p.RequireFeeAware || p.BaseFeePerUnit!=0{return FeeQuote{},ErrFeeAwareRequired}
		return FeeQuote{ResourceUnits:resourceUnits},nil
	}
	if resourceUnits==0{return FeeQuote{},ErrInvalidFeeFields}
	if tx.FeeCapPerUnit<p.BaseFeePerUnit{return FeeQuote{},ErrFeeBelowBase}
	if p.MaxFeePerUnit!=0 && tx.FeeCapPerUnit>p.MaxFeePerUnit{return FeeQuote{},ErrFeeLimitExceeded}
	if p.MaxTipPerUnit!=0 && tx.TipPerUnit>p.MaxTipPerUnit{return FeeQuote{},ErrFeeLimitExceeded}
	if tx.TipPerUnit>math.MaxUint64-p.BaseFeePerUnit{return FeeQuote{},ErrFeeOverflow}
	effective:=p.BaseFeePerUnit+tx.TipPerUnit
	if effective>tx.FeeCapPerUnit{return FeeQuote{},ErrInvalidFeeFields}
	maximum,err:=multiplyFee(tx.FeeCapPerUnit,resourceUnits);if err!=nil{return FeeQuote{},err}
	estimated,err:=multiplyFee(effective,resourceUnits);if err!=nil{return FeeQuote{},err}
	priority,err:=multiplyFee(tx.TipPerUnit,resourceUnits);if err!=nil{return FeeQuote{},err}
	if p.MaxTotalFee!=0 && maximum>p.MaxTotalFee{return FeeQuote{},ErrFeeLimitExceeded}
	return FeeQuote{ResourceUnits:resourceUnits,BaseFeePerUnit:p.BaseFeePerUnit,FeeCapPerUnit:tx.FeeCapPerUnit,TipPerUnit:tx.TipPerUnit,EffectiveFeePerUnit:effective,MaximumFee:maximum,EstimatedFee:estimated,PriorityFee:priority},nil
}

func (p FeePolicy) Validate(tx Transaction) error {
	_,err:=p.Quote(tx,EstimateResourceUnits(tx))
	return err
}

 
// DefaultFeePolicy is the initial chain-wide v1 settlement schedule. Every
// chain-aware node uses the same deterministic base fee and fee limits.
func DefaultFeePolicy() FeePolicy {
	return FeePolicy{BaseFeePerUnit:1, MaxFeePerUnit:1000000, MaxTipPerUnit:100000, MaxTotalFee:1000000000, RequireFeeAware:true}
}
