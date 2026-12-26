package economics

import (
	"crypto/ed25519"
	"encoding/hex"
	"math"
	"sort"
)

// JailRecord is the canonical, consensus-committed suspension record for a validator.
// EvidenceID binds the suspension to the offence that caused it; UnjailedAtHeight
// remains zero until a valid self-authorized unjail action is committed.
type JailRecord struct {
	ValidatorPublicKey string `json:"validator_public_key"`
	EvidenceID string `json:"evidence_id"`
	JailedAtHeight uint64 `json:"jailed_at_height"`
	JailedUntilHeight uint64 `json:"jailed_until_height"`
	UnjailedAtHeight uint64 `json:"unjailed_at_height,omitempty"`
}

type State struct {
	Governance GovernanceState `json:"governance"`
	Height uint64 `json:"height"`
	Delegations map[string]map[string]uint64 `json:"delegations"` // owner account ID -> validator public-key hex -> active stake
	Commissions map[string]uint32 `json:"commissions"`
	Unbondings []UnbondingEntry `json:"unbondings"`
	CommunityPool uint64 `json:"community_pool"`
	MintedSupply uint64 `json:"minted_supply"`
	BurnedSupply uint64 `json:"burned_supply"`
	SlashRecords map[string]SlashRecord `json:"slash_records"`
	JailedValidators map[string]JailRecord `json:"jailed_validators"`
}

type BalanceChanges struct {
	Debits map[string]uint64
	Credits map[string]uint64
}

type SlashResult struct {
	TotalSlashed uint64
	Burned uint64
	Community uint64
	JailedUntilHeight uint64
}

func NewState() State {
	return State{Governance:NewGovernanceState(),Delegations:make(map[string]map[string]uint64),Commissions:make(map[string]uint32),Unbondings:[]UnbondingEntry{},SlashRecords:make(map[string]SlashRecord),JailedValidators:make(map[string]JailRecord)}
}

func (s State) clone() State {
	out:=s
	out.Governance=s.Governance.clone()
	out.Delegations=make(map[string]map[string]uint64,len(s.Delegations))
	out.Commissions=make(map[string]uint32,len(s.Commissions))
	for validator,commission:=range s.Commissions{out.Commissions[validator]=commission}
	for owner,positions:=range s.Delegations{
		copyPositions:=make(map[string]uint64,len(positions))
		for validator,amount:=range positions{copyPositions[validator]=amount}
		out.Delegations[owner]=copyPositions
	}
	out.SlashRecords=make(map[string]SlashRecord,len(s.SlashRecords));for id,record:=range s.SlashRecords{out.SlashRecords[id]=record}
	out.JailedValidators=make(map[string]JailRecord,len(s.JailedValidators));for id,record:=range s.JailedValidators{out.JailedValidators[id]=record}
	out.Unbondings=make([]UnbondingEntry,len(s.Unbondings))
	for i,item:=range s.Unbondings{out.Unbondings[i]=item;out.Unbondings[i].ValidatorPublicKey=append(ed25519.PublicKey(nil),item.ValidatorPublicKey...)}
	return out
}

func (s State) Bond(owner string,validator ed25519.PublicKey,amount uint64)(State,BalanceChanges,error){
	if owner==""||len(validator)!=ed25519.PublicKeySize||amount==0{return State{},BalanceChanges{},ErrInvalidStake}
	next:=s.clone();key:=hex.EncodeToString(validator)
	if next.Delegations[owner]==nil{next.Delegations[owner]=make(map[string]uint64)}
	current:=next.Delegations[owner][key]
	if math.MaxUint64-current<amount{return State{},BalanceChanges{},ErrArithmeticOverflow}
	next.Delegations[owner][key]=current+amount
	return next,BalanceChanges{Debits:map[string]uint64{owner:amount},Credits:map[string]uint64{}},nil
}

func (s State) Unbond(owner string,validator ed25519.PublicKey,amount,height,delay uint64)(State,error){
	if owner==""||len(validator)!=ed25519.PublicKeySize||amount==0{return State{},ErrInvalidStake}
	next:=s.clone();key:=hex.EncodeToString(validator)
	positions:=next.Delegations[owner]
	if positions==nil||positions[key]<amount{return State{},ErrInvalidStake}
	entry,err:=NewUnbondingEntry(owner,validator,amount,height,delay);if err!=nil{return State{},err}
	positions[key]-=amount
	if positions[key]==0{delete(positions,key)}
	if len(positions)==0{delete(next.Delegations,owner)}
	next.Unbondings=append(next.Unbondings,entry)
	sort.Slice(next.Unbondings,func(i,j int)bool{
		if next.Unbondings[i].ReleaseHeight!=next.Unbondings[j].ReleaseHeight{return next.Unbondings[i].ReleaseHeight<next.Unbondings[j].ReleaseHeight}
		if next.Unbondings[i].Owner!=next.Unbondings[j].Owner{return next.Unbondings[i].Owner<next.Unbondings[j].Owner}
		return hex.EncodeToString(next.Unbondings[i].ValidatorPublicKey)<hex.EncodeToString(next.Unbondings[j].ValidatorPublicKey)
	})
	return next,nil
}

func (s State) Withdraw(owner string,validator ed25519.PublicKey,height uint64)(State,BalanceChanges,error){
	if owner==""||len(validator)!=ed25519.PublicKeySize{return State{},BalanceChanges{},ErrInvalidStake}
	next:=s.clone();key:=hex.EncodeToString(validator);var total uint64
	remaining:=make([]UnbondingEntry,0,len(next.Unbondings))
	for _,entry:=range next.Unbondings{
		if entry.Owner==owner&&hex.EncodeToString(entry.ValidatorPublicKey)==key&&entry.Withdrawable(height){
			if math.MaxUint64-total<entry.Amount{return State{},BalanceChanges{},ErrArithmeticOverflow}
			total+=entry.Amount
		}else{remaining=append(remaining,entry)}
	}
	if total==0{return State{},BalanceChanges{},ErrInvalidStake}
	next.Unbondings=remaining
	return next,BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{owner:total}},nil
}

func (s State) PowerForOwner(owner string)(uint64,error){
	var total uint64
	for _,amount:=range s.Delegations[owner]{if math.MaxUint64-total<amount{return 0,ErrArithmeticOverflow};total+=amount}
	return total,nil
}

func (s State) ValidatorStakes()([]ValidatorStake,error){
	totals:=make(map[string]uint64)
	self:=make(map[string]uint64)
	for owner,positions:=range s.Delegations{
		for validator,amount:=range positions{
			if math.MaxUint64-totals[validator]<amount{return nil,ErrArithmeticOverflow}
			totals[validator]+=amount
			if owner==validator{if math.MaxUint64-self[validator]<amount{return nil,ErrArithmeticOverflow};self[validator]+=amount}
		}
	}
	keys:=make([]string,0,len(totals));for key:=range totals{keys=append(keys,key)};sort.Strings(keys)
	out:=make([]ValidatorStake,0,len(keys))
	for _,key:=range keys{
		if jail,jailed:=s.JailedValidators[key];jailed&&jail.UnjailedAtHeight==0{continue}
		pub,err:=hex.DecodeString(key);if err!=nil||len(pub)!=ed25519.PublicKeySize{return nil,ErrInvalidStake}
		out=append(out,ValidatorStake{PublicKey:ed25519.PublicKey(pub),SelfBond:self[key],TotalBonded:totals[key],CommissionPPM:s.Commissions[key]})
	}
	return out,nil
}

func (s State) TotalBonded()(uint64,error){
	var total uint64
	for _,positions:=range s.Delegations{for _,amount:=range positions{if math.MaxUint64-total<amount{return 0,ErrArithmeticOverflow};total+=amount}}
	return total,nil
}

func (s State) TotalUnbonding()(uint64,error){
	var total uint64
	for _,entry:=range s.Unbondings{if math.MaxUint64-total<entry.Amount{return 0,ErrArithmeticOverflow};total+=entry.Amount}
	return total,nil
}


// Clone returns an independent copy of the economic state.
func (s State) Clone()State{return s.clone()}
