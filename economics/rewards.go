package economics

import (
	"crypto/ed25519"
	"encoding/hex"
	"math"
	"sort"
)

type RewardShare struct {
	PublicKey ed25519.PublicKey
	Power uint64
	CommissionPPM uint32
}

type RewardAllocation struct {
	ValidatorPublicKey string
	Gross uint64
	Commission uint64
	DelegatorPool uint64
}

type RewardDistribution struct {
	TotalMinted uint64
	CommunityPool uint64
	Allocations []RewardAllocation
}

// CalculateBlockRewards deterministically splits a fixed block reward by
// validator power, then applies each validator's commission. Integer
// remainders are assigned to the community pool, never silently discarded.
func CalculateBlockRewards(reward uint64,communityTaxPPM uint32,shares []RewardShare)(RewardDistribution,error){
	if uint64(communityTaxPPM)>PartsPerMillion{return RewardDistribution{},ErrInvalidReward}
	if reward==0{return RewardDistribution{Allocations:[]RewardAllocation{}},nil}
	if len(shares)==0{return RewardDistribution{},ErrInvalidReward}
	ordered:=append([]RewardShare(nil),shares...)
	sort.Slice(ordered,func(i,j int)bool{return string(ordered[i].PublicKey)<string(ordered[j].PublicKey)})
	var totalPower uint64
	for i,share:=range ordered{
		if len(share.PublicKey)!=ed25519.PublicKeySize || share.Power==0 || uint64(share.CommissionPPM)>PartsPerMillion{return RewardDistribution{},ErrInvalidReward}
		if i>0 && string(ordered[i-1].PublicKey)==string(share.PublicKey){return RewardDistribution{},ErrInvalidReward}
		if math.MaxUint64-totalPower<share.Power{return RewardDistribution{},ErrArithmeticOverflow}
		totalPower+=share.Power
	}
	tax,err:=mulDivFloor(reward,uint64(communityTaxPPM),PartsPerMillion);if err!=nil{return RewardDistribution{},err}
	distributable:=reward-tax
	out:=RewardDistribution{TotalMinted:reward,CommunityPool:tax,Allocations:make([]RewardAllocation,0,len(ordered))}
	var allocated uint64
	for _,share:=range ordered{
		gross,err:=mulDivFloor(distributable,share.Power,totalPower);if err!=nil{return RewardDistribution{},err}
		commission,err:=mulDivFloor(gross,uint64(share.CommissionPPM),PartsPerMillion);if err!=nil{return RewardDistribution{},err}
		if math.MaxUint64-allocated<gross{return RewardDistribution{},ErrArithmeticOverflow}
		allocated+=gross
		out.Allocations=append(out.Allocations,RewardAllocation{ValidatorPublicKey:hex.EncodeToString(share.PublicKey),Gross:gross,Commission:commission,DelegatorPool:gross-commission})
	}
	if allocated>distributable{return RewardDistribution{},ErrArithmeticOverflow}
	out.CommunityPool+=distributable-allocated
	return out,nil
}



// CheckSupply enforces initial + minted = circulating + burned and an
// optional maximum-supply ceiling.
func CheckSupply(initial,minted,burned,circulating,maxSupply uint64)error{
	if math.MaxUint64-initial<minted || math.MaxUint64-circulating<burned{return ErrArithmeticOverflow}
	total:=initial+minted
	if maxSupply>0 && total>maxSupply{return ErrMaximumSupplyExceeded}
	if circulating+burned!=total{return ErrSupplyInvariant}
	return nil
}


// CheckEconomicSupply reconciles all economic compartments. Bonded and
// unbonding stake are excluded from liquid balances, while the community pool
// remains circulating supply. Burns are permanently excluded.
func CheckEconomicSupply(initial,minted,burned,liquid,bonded,unbonding,community,maxSupply uint64)error{
	total:=initial
	for _,value:=range []uint64{minted}{if math.MaxUint64-total<value{return ErrArithmeticOverflow};total+=value}
	if maxSupply>0&&total>maxSupply{return ErrMaximumSupplyExceeded}
	circulating:=uint64(0)
	for _,value:=range []uint64{liquid,bonded,unbonding,community,burned}{
		if math.MaxUint64-circulating<value{return ErrArithmeticOverflow}
		circulating+=value
	}
	if circulating!=total{return ErrSupplyInvariant}
	return nil
}


// CheckSupply reconciles a staking state against the aggregate liquid account
// balances supplied by the canonical account ledger.
func (s State) CheckSupply(initialSupply,liquidBalances,maxSupply uint64)error{
	if err:=s.Validate();err!=nil{return err}
	bonded,err:=s.TotalBonded();if err!=nil{return err}
	unbonding,err:=s.TotalUnbonding();if err!=nil{return err}
	return CheckEconomicSupply(initialSupply,s.MintedSupply,s.BurnedSupply,liquidBalances,bonded,unbonding,s.CommunityPool,maxSupply)
}
