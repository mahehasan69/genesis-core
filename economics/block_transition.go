package economics

import "crypto/ed25519"

type StakingOperation struct {
	Owner string
	ValidatorPublicKey ed25519.PublicKey
	Action StakingAction
	Amount uint64
}

func mergeBalanceChanges(total *BalanceChanges,next BalanceChanges)error{
	if total.Debits==nil{total.Debits=make(map[string]uint64)}
	if total.Credits==nil{total.Credits=make(map[string]uint64)}
	for owner,amount:=range next.Debits{
		sum,err:=addPower(total.Debits[owner],amount);if err!=nil{return err};total.Debits[owner]=sum
	}
	for owner,amount:=range next.Credits{
		sum,err:=addPower(total.Credits[owner],amount);if err!=nil{return err};total.Credits[owner]=sum
	}
	return nil
}

// ApplyStakingBlock applies all staking operations for one canonical block on
// a private state copy, aggregates liquid balance changes, and advances the
// economic height once. Any invalid operation rejects the entire batch.
func ApplyStakingBlock(state State,policy Policy,height uint64,operations []StakingOperation)(State,BalanceChanges,error){
	if state.Height==^uint64(0)||height!=state.Height+1{return State{},BalanceChanges{},ErrInvalidStake}
	next:=state.clone()
	changes:=BalanceChanges{Debits:make(map[string]uint64),Credits:make(map[string]uint64)}
	for _,operation:=range operations{
		updated,delta,err:=ApplyStakingAction(next,policy,operation.Owner,operation.ValidatorPublicKey,operation.Action,operation.Amount,height)
		if err!=nil{return State{},BalanceChanges{},err}
		if err=mergeBalanceChanges(&changes,delta);err!=nil{return State{},BalanceChanges{},err}
		next=updated
	}
	next,err:=next.AdvanceHeight(height)
	if err!=nil{return State{},BalanceChanges{},err}
	return next,changes,nil
}
