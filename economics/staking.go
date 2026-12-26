package economics

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"math"
	"math/bits"
	"sort"

	"github.com/mahehasan69/genesis-core/consensus"
)

type ValidatorStake struct {
	PublicKey ed25519.PublicKey
	SelfBond uint64
	TotalBonded uint64
	CommissionPPM uint32
}

type SelectedValidator struct {
	PublicKey string
	Power uint64
	SelfBond uint64
	TotalBonded uint64
	CommissionPPM uint32
}

// ValidatorSetFromStake deterministically selects the highest-bonded eligible
// validators, breaking equal-stake ties by ascending public-key bytes.
func ValidatorSetFromStake(stakes []ValidatorStake, policy Policy) (*consensus.ValidatorSet,[]SelectedValidator,error) {
	if err:=policy.Validate(0);err!=nil{return nil,nil,err}
	candidates:=make([]ValidatorStake,0,len(stakes))
	seen:=make(map[string]struct{},len(stakes))
	var totalBonded uint64
	for _,stake:=range stakes {
		if len(stake.PublicKey)!=ed25519.PublicKeySize || stake.TotalBonded==0 || stake.SelfBond>stake.TotalBonded ||
			stake.CommissionPPM>policy.MaxCommissionPPM { return nil,nil,ErrInvalidStake }
		if math.MaxUint64-totalBonded<stake.TotalBonded{return nil,nil,ErrArithmeticOverflow};totalBonded+=stake.TotalBonded
		id:=hex.EncodeToString(stake.PublicKey)
		if _,ok:=seen[id];ok{return nil,nil,ErrInvalidStake}
		seen[id]=struct{}{}
		if stake.SelfBond>=policy.MinSelfBond { candidates=append(candidates,stake) }
	}
	sort.Slice(candidates,func(i,j int)bool{
		if candidates[i].TotalBonded!=candidates[j].TotalBonded{return candidates[i].TotalBonded>candidates[j].TotalBonded}
		return bytes.Compare(candidates[i].PublicKey,candidates[j].PublicKey)<0
	})
	if len(candidates)>int(policy.MaxValidators){candidates=candidates[:policy.MaxValidators]}
	if len(candidates)==0{return nil,nil,ErrNoEligibleValidators}
	validators:=make([]consensus.Validator,0,len(candidates))
	selected:=make([]SelectedValidator,0,len(candidates))
	for _,stake:=range candidates{
		power:=stake.TotalBonded
		if policy.MaxPowerPerValidator>0 && power>policy.MaxPowerPerValidator{power=policy.MaxPowerPerValidator}
		if power==0{return nil,nil,ErrInvalidStake}
		pub:=append(ed25519.PublicKey(nil),stake.PublicKey...)
		validators=append(validators,consensus.Validator{PublicKey:pub,Power:power})
		selected=append(selected,SelectedValidator{PublicKey:hex.EncodeToString(pub),Power:power,SelfBond:stake.SelfBond,TotalBonded:stake.TotalBonded,CommissionPPM:stake.CommissionPPM})
	}
	set,err:=consensus.NewValidatorSet(validators)
	if err!=nil{return nil,nil,err}
	return set,selected,nil
}

type UnbondingEntry struct {
	Owner string
	ValidatorPublicKey ed25519.PublicKey
	Amount uint64
	CreatedHeight uint64
	ReleaseHeight uint64
}

func NewUnbondingEntry(owner string,validator ed25519.PublicKey,amount,currentHeight,delay uint64)(UnbondingEntry,error){
	if owner=="" || len(validator)!=ed25519.PublicKeySize || amount==0 || delay==0 || math.MaxUint64-currentHeight<delay{return UnbondingEntry{},ErrInvalidStake}
	return UnbondingEntry{Owner:owner,ValidatorPublicKey:append(ed25519.PublicKey(nil),validator...),Amount:amount,CreatedHeight:currentHeight,ReleaseHeight:currentHeight+delay},nil
}

func (e UnbondingEntry) Withdrawable(height uint64)bool{return e.Amount>0 && height>=e.ReleaseHeight}

// mulDivFloor computes floor(a*b/denominator) without overflowing uint64.
func mulDivFloor(a,b,denominator uint64)(uint64,error){
	if denominator==0{return 0,ErrInvalidReward}
	hi,lo:=bits.Mul64(a,b)
	if hi>=denominator{return 0,ErrArithmeticOverflow}
	q,_:=bits.Div64(hi,lo,denominator)
	return q,nil
}

// SlashAmount computes a deterministic proportional penalty in parts per
// million. The caller records evidence and updates bonded balances atomically.
func SlashAmount(bonded uint64,ratePPM uint32)(slashed,remaining uint64,err error){
	if uint64(ratePPM)>PartsPerMillion{return 0,0,ErrInvalidPolicy}
	slashed,err=mulDivFloor(bonded,uint64(ratePPM),PartsPerMillion)
	if err!=nil{return 0,0,err}
	return slashed,bonded-slashed,nil
}
