package core

import (
	"math"

	"github.com/mahehasan69/genesis-core/economics"
)

func economicOperationsFromTransactions(transactions []Transaction)([]economics.StakingOperation,error){
	operations:=make([]economics.StakingOperation,0)
	for _,tx:=range transactions{
		if tx.Action==ActionTransfer{continue}
		if tx.Version!=TransactionVersionEconomic{return nil,ErrUnsupportedTransactionAction}
		var action economics.StakingAction
		switch tx.Action{
		case ActionBond: action=economics.StakingBond
		case ActionUnbond: action=economics.StakingUnbond
		case ActionWithdraw: action=economics.StakingWithdraw
		default:return nil,ErrUnsupportedTransactionAction
		}
		operations=append(operations,economics.StakingOperation{
			Owner:AccountID(tx.Sender),
			ValidatorPublicKey:append([]byte(nil),tx.Recipient...),
			Action:action,
			Amount:tx.Amount,
		})
	}
	return operations,nil
}

func applyEconomicBalanceChanges(accounts map[string]Account,changes economics.BalanceChanges)error{
	for owner,amount:=range changes.Debits{
		account:=accounts[owner]
		if account.Balance<amount{return ErrInsufficientFunds}
		account.Balance-=amount
		accounts[owner]=account
	}
	for owner,amount:=range changes.Credits{
		account:=accounts[owner]
		if math.MaxUint64-account.Balance<amount{return ErrFeeOverflow}
		account.Balance+=amount
		accounts[owner]=account
	}
	return nil
}

func economicStateForTransactions(state economics.State,policy economics.Policy,height uint64,transactions []Transaction)(economics.State,error){
	operations,err:=economicOperationsFromTransactions(transactions)
	if err!=nil{return economics.State{},err}
	next,_,err:=economics.ApplyStakingBlock(state,policy,height,operations)
	if err!=nil{return economics.State{},err}
	return next,nil
}

// EconomicStateRootForTransactions computes the deterministic post-block
// staking root without mutating the canonical ledger.
func (l *Ledger) EconomicStateRootForTransactions(transactions []Transaction,height uint64)(string,error){
	if l==nil{return "",ErrInvalidBlock}
	currentRoot,err:=l.economicState.Root()
	if err!=nil||currentRoot!=l.EconomicStateRoot(){return "",ErrInvalidBlock}
	next,err:=economicStateForTransactions(l.economicState,l.economicPolicy,height,transactions)
	if err!=nil{return "",err}
	return next.Root()
}

func (l *Ledger) EconomicStateSnapshot()economics.State{
	if l==nil{return economics.NewState()}
	return l.economicState.Clone()
}

func validateEconomicPolicyForGenesis(allocations map[string]uint64,policy economics.Policy)error{
	var supply uint64
	for _,amount:=range allocations{
		if math.MaxUint64-supply<amount{return economics.ErrArithmeticOverflow}
		supply+=amount
	}
	return policy.Validate(supply)
}
