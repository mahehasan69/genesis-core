package economics

import (
	"encoding/hex"
	"math"
	"sort"
)

type slashPosition struct {
	owner string
	amount uint64
	unbondIndex int
}

func (s State) SlashValidator(validator []byte,ratePPM,burnPPM uint32)(State,SlashResult,error){
	if len(validator)!=32||uint64(ratePPM)>PartsPerMillion||uint64(burnPPM)>PartsPerMillion{return State{},SlashResult{},ErrInvalidStake}
	key:=hex.EncodeToString(validator)
	next:=s.clone()
	positions:=make([]slashPosition,0)
	var total uint64
	for owner,delegations:=range next.Delegations{
		if amount:=delegations[key];amount>0{
			if math.MaxUint64-total<amount{return State{},SlashResult{},ErrArithmeticOverflow}
			total+=amount;positions=append(positions,slashPosition{owner:owner,amount:amount,unbondIndex:-1})
		}
	}
	for i,entry:=range next.Unbondings{
		if hex.EncodeToString(entry.ValidatorPublicKey)==key&&entry.Amount>0{
			if math.MaxUint64-total<entry.Amount{return State{},SlashResult{},ErrArithmeticOverflow}
			total+=entry.Amount;positions=append(positions,slashPosition{owner:entry.Owner,amount:entry.Amount,unbondIndex:i})
		}
	}
	if total==0{return State{},SlashResult{},ErrInvalidStake}
	slashed,_,err:=SlashAmount(total,ratePPM);if err!=nil{return State{},SlashResult{},err}
	if slashed==0{return next,SlashResult{},nil}
	sort.Slice(positions,func(i,j int)bool{
		if positions[i].owner!=positions[j].owner{return positions[i].owner<positions[j].owner}
		return positions[i].unbondIndex<positions[j].unbondIndex
	})
	allocations:=make([]uint64,len(positions));var allocated uint64
	for i,position:=range positions{
		amount,err:=mulDivFloor(slashed,position.amount,total);if err!=nil{return State{},SlashResult{},err}
		allocations[i]=amount;allocated+=amount
	}
	remainder:=slashed-allocated
	for i:=0;remainder>0;i++{
		if i>=len(positions){i=0}
		if allocations[i]<positions[i].amount{allocations[i]++;remainder--}
	}
	for i,position:=range positions{
		amount:=allocations[i]
		if amount==0{continue}
		if position.unbondIndex<0{
			delegations:=next.Delegations[position.owner]
			delegations[key]-=amount
			if delegations[key]==0{delete(delegations,key)}
			if len(delegations)==0{delete(next.Delegations,position.owner)}
		}else{
			next.Unbondings[position.unbondIndex].Amount-=amount
		}
	}
	filtered:=next.Unbondings[:0]
	for _,entry:=range next.Unbondings{if entry.Amount>0{filtered=append(filtered,entry)}}
	next.Unbondings=filtered
	burned,err:=mulDivFloor(slashed,uint64(burnPPM),PartsPerMillion);if err!=nil{return State{},SlashResult{},err}
	community:=slashed-burned
	if math.MaxUint64-next.BurnedSupply<burned||math.MaxUint64-next.CommunityPool<community{return State{},SlashResult{},ErrArithmeticOverflow}
	next.BurnedSupply+=burned;next.CommunityPool+=community
	return next,SlashResult{TotalSlashed:slashed,Burned:burned,Community:community},nil
}

func (s State) DistributeBlockReward(policy Policy,initialSupply uint64,shares []RewardShare)(State,BalanceChanges,RewardDistribution,error){
	if err:=s.Validate();err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	if err:=policy.Validate(initialSupply);err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	if policy.BlockReward==0{return s.clone(),BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{}},RewardDistribution{Allocations:[]RewardAllocation{}},nil}
	if math.MaxUint64-s.MintedSupply<policy.BlockReward{return State{},BalanceChanges{},RewardDistribution{},ErrArithmeticOverflow}
	nextMinted:=s.MintedSupply+policy.BlockReward
	if policy.MaxSupply>0&&(math.MaxUint64-initialSupply<nextMinted||initialSupply+nextMinted>policy.MaxSupply){return State{},BalanceChanges{},RewardDistribution{},ErrMaximumSupplyExceeded}
	seenShares:=make(map[string]struct{},len(shares))
	for _,share:=range shares{
		if len(share.PublicKey)!=32||share.CommissionPPM>policy.MaxCommissionPPM{return State{},BalanceChanges{},RewardDistribution{},ErrInvalidReward}
		key:=hex.EncodeToString(share.PublicKey)
		if _,exists:=seenShares[key];exists{return State{},BalanceChanges{},RewardDistribution{},ErrInvalidReward}
		seenShares[key]=struct{}{}
		if share.CommissionPPM!=s.Commissions[key]{return State{},BalanceChanges{},RewardDistribution{},ErrInvalidReward}
	}
	stakes,err:=s.ValidatorStakes();if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	selected,err:=ValidatorSetFromStake(stakes,policy);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	if len(selected)!=len(shares){return State{},BalanceChanges{},RewardDistribution{},ErrInvalidReward}
	selectedByKey:=make(map[string]SelectedValidator,len(selected))
	for _,validator:=range selected{selectedByKey[validator.PublicKey]=validator}
	for _,share:=range shares{
		validator,ok:=selectedByKey[hex.EncodeToString(share.PublicKey)]
		if !ok||validator.Power!=share.Power||validator.CommissionPPM!=share.CommissionPPM{return State{},BalanceChanges{},RewardDistribution{},ErrInvalidReward}
	}
	distribution,err:=CalculateBlockRewards(policy.BlockReward,policy.CommunityTaxPPM,shares);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
	next:=s.clone();next.MintedSupply=nextMinted
	credits:=make(map[string]uint64)
	community:=distribution.CommunityPool
	for _,allocation:=range distribution.Allocations{
		if _,err:=hex.DecodeString(allocation.ValidatorPublicKey);err!=nil{return State{},BalanceChanges{},RewardDistribution{},ErrInvalidReward}
		validatorOwner:=allocation.ValidatorPublicKey
		if allocation.Commission>0{credits[validatorOwner],err=addPower(credits[validatorOwner],allocation.Commission);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}}
		delegators:=make([]struct{owner string;amount uint64},0)
		var totalStake uint64
		for owner,positions:=range next.Delegations{
			if amount:=positions[allocation.ValidatorPublicKey];amount>0{
				if math.MaxUint64-totalStake<amount{return State{},BalanceChanges{},RewardDistribution{},ErrArithmeticOverflow}
				totalStake+=amount;delegators=append(delegators,struct{owner string;amount uint64}{owner,amount})
			}
		}
		sort.Slice(delegators,func(i,j int)bool{return delegators[i].owner<delegators[j].owner})
		if totalStake==0{community,err=addPower(community,allocation.DelegatorPool);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err};continue}
		var paid uint64
		for _,delegator:=range delegators{
			amount,err:=mulDivFloor(allocation.DelegatorPool,delegator.amount,totalStake);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
			credits[delegator.owner],err=addPower(credits[delegator.owner],amount);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}
			paid+=amount
		}
		if allocation.DelegatorPool-paid>0{community,err=addPower(community,allocation.DelegatorPool-paid);if err!=nil{return State{},BalanceChanges{},RewardDistribution{},err}}
	}
	if math.MaxUint64-next.CommunityPool<community{return State{},BalanceChanges{},RewardDistribution{},ErrArithmeticOverflow}
	next.CommunityPool+=community
	return next,BalanceChanges{Debits:map[string]uint64{},Credits:credits},distribution,nil
}
