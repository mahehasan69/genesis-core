package economics

import (
	"crypto/ed25519"
	"encoding/hex"
)

type StakingAction uint8
const (
	StakingBond StakingAction = iota+1
	StakingUnbond
	StakingWithdraw
	StakingSetCommission
	StakingUnjail
)

// ApplyStakingAction applies one deterministic staking operation. The caller
// must apply returned liquid-balance changes in the same canonical block
// transition; this package never mutates an account ledger itself.
func ApplyStakingAction(state State,policy Policy,owner string,validator ed25519.PublicKey,action StakingAction,amount,height uint64)(State,BalanceChanges,error){
	if err:=state.Validate();err!=nil{return State{},BalanceChanges{},err}
	if err:=policy.Validate(0);err!=nil{return State{},BalanceChanges{},err}
	if state.Height==^uint64(0)||height!=state.Height+1{return State{},BalanceChanges{},ErrInvalidStake}
	if owner==""||len(validator)!=ed25519.PublicKeySize{return State{},BalanceChanges{},ErrInvalidStake}
	if action!=StakingSetCommission&&action!=StakingUnjail&&amount==0{return State{},BalanceChanges{},ErrInvalidStake}
	if action==StakingUnjail&&amount!=0{return State{},BalanceChanges{},ErrInvalidStake}
	switch action{
	case StakingBond:
		next,changes,err:=state.Bond(owner,validator,amount)
		if err!=nil{return State{},BalanceChanges{},err}
		return next,changes,nil
	case StakingUnbond:
		next,err:=state.Unbond(owner,validator,amount,height,policy.UnbondingBlocks)
		if err!=nil{return State{},BalanceChanges{},err}
		return next,BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{}},nil
	case StakingWithdraw:
		next,changes,err:=state.WithdrawAmount(owner,validator,amount,height)
		if err!=nil{return State{},BalanceChanges{},err}
		return next,changes,nil
	case StakingUnjail:
		next,err:=state.UnjailValidator(owner,validator,height,policy)
		if err!=nil{return State{},BalanceChanges{},err}
		return next,BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{}},nil
	case StakingSetCommission:
		if amount>uint64(policy.MaxCommissionPPM)||amount>uint64(^uint32(0)){return State{},BalanceChanges{},ErrInvalidStake}
		next,err:=state.SetValidatorCommission(owner,validator,uint32(amount),policy)
		if err!=nil{return State{},BalanceChanges{},err}
		return next,BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{}},nil
	default:
		return State{},BalanceChanges{},ErrInvalidStake
	}
}

// WithdrawAmount releases an exact amount from the owner's matured entries,
// consuming earliest-release entries first. Partial withdrawals are supported.
func (s State) WithdrawAmount(owner string,validator ed25519.PublicKey,amount,height uint64)(State,BalanceChanges,error){
	if owner==""||len(validator)!=ed25519.PublicKeySize||amount==0{return State{},BalanceChanges{},ErrInvalidStake}
	next:=s.clone()
	remainingAmount:=amount
	for i:=range next.Unbondings{
		entry:=&next.Unbondings[i]
		if entry.Owner!=owner||string(entry.ValidatorPublicKey)!=string(validator)||!entry.Withdrawable(height){continue}
		take:=entry.Amount
		if take>remainingAmount{take=remainingAmount}
		entry.Amount-=take
		remainingAmount-=take
		if remainingAmount==0{break}
	}
	if remainingAmount!=0{return State{},BalanceChanges{},ErrInvalidStake}
	filtered:=make([]UnbondingEntry,0,len(next.Unbondings))
	for _,entry:=range next.Unbondings{if entry.Amount>0{filtered=append(filtered,entry)}}
	next.Unbondings=filtered
	return next,BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{owner:amount}},nil
}



// AdvanceHeight commits one completed block height into the economic state.
// It must be called once after all economic actions for that block succeed.
func (s State) AdvanceHeight(height uint64)(State,error){
	if s.Height==^uint64(0)||height!=s.Height+1{return State{},ErrInvalidStake}
	if err:=s.Validate();err!=nil{return State{},err}
	next:=s.clone()
	next.Height=height
	return next,nil
}


// SetValidatorCommission is self-authorized: only the validator's own
// account may change its committed commission, and it must meet self-bond.
func (s State) SetValidatorCommission(owner string,validator ed25519.PublicKey,commissionPPM uint32,policy Policy)(State,error){
	if err:=s.Validate();err!=nil{return State{},err}
	if err:=policy.Validate(0);err!=nil{return State{},err}
	if owner==""||len(validator)!=ed25519.PublicKeySize||owner!=hex.EncodeToString(validator)||commissionPPM>policy.MaxCommissionPPM{return State{},ErrInvalidStake}
	if s.Delegations[owner][owner]<policy.MinSelfBond{return State{},ErrInvalidStake}
	next:=s.clone()
	key:=hex.EncodeToString(validator)
	if commissionPPM==0{delete(next.Commissions,key)}else{next.Commissions[key]=commissionPPM}
	return next,nil
}
