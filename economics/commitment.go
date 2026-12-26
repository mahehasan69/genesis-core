package economics

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"crypto/ed25519"
	"math"
	"sort"
)

func appendUint64(dst []byte,value uint64)[]byte{
	var raw [8]byte
	binary.BigEndian.PutUint64(raw[:],value)
	return append(dst,raw[:]...)
}

func appendBytes(dst,value []byte)[]byte{
	dst=appendUint64(dst,uint64(len(value)))
	return append(dst,value...)
}

// Validate checks canonical staking-state invariants before commitment or
// persistence. Empty positions are forbidden so one state has one encoding.
func (s State) Validate()error{
	var total uint64
	if err:=s.Governance.Validate();err!=nil{return err}
	for owner,positions:=range s.Delegations{
		if owner==""||len(positions)==0{return ErrInvalidStake}
		for validator,amount:=range positions{
			raw,err:=hex.DecodeString(validator)
			if err!=nil||len(raw)!=32||hex.EncodeToString(raw)!=validator||amount==0{return ErrInvalidStake}
			if math.MaxUint64-total<amount{return ErrArithmeticOverflow}
			total+=amount
		}
	}
	for validator,commission:=range s.Commissions{
		raw,err:=hex.DecodeString(validator)
		if err!=nil||len(raw)!=32||hex.EncodeToString(raw)!=validator||uint64(commission)>PartsPerMillion{return ErrInvalidStake}
	}
	for _,entry:=range s.Unbondings{
		if entry.Owner==""||len(entry.ValidatorPublicKey)!=32||entry.Amount==0||entry.ReleaseHeight<=entry.CreatedHeight{return ErrInvalidStake}
		if math.MaxUint64-total<entry.Amount{return ErrArithmeticOverflow}
		total+=entry.Amount
	}
	for id,record:=range s.SlashRecords{
		raw,err:=hex.DecodeString(id);if err!=nil||len(raw)!=32||hex.EncodeToString(raw)!=id||record.EvidenceID!=id{return ErrInvalidDoubleSignEvidence}
		validator,err:=hex.DecodeString(record.ValidatorPublicKey);if err!=nil||len(validator)!=ed25519.PublicKeySize||hex.EncodeToString(validator)!=record.ValidatorPublicKey||record.Height==0||record.AppliedAtHeight<=record.Height||(record.Step!=1&&record.Step!=2)||record.Burned>record.TotalSlashed||record.Community!=record.TotalSlashed-record.Burned{return ErrInvalidDoubleSignEvidence}
	}
	for validator,record:=range s.JailedValidators{
		raw,err:=hex.DecodeString(validator)
		if err!=nil||len(raw)!=ed25519.PublicKeySize||hex.EncodeToString(raw)!=validator||
			record.ValidatorPublicKey!=validator||record.EvidenceID==""||record.JailedAtHeight==0||
			record.JailedUntilHeight<=record.JailedAtHeight||
			(record.UnjailedAtHeight!=0&&record.UnjailedAtHeight<record.JailedUntilHeight){return ErrInvalidDoubleSignEvidence}
		if _,ok:=s.SlashRecords[record.EvidenceID];!ok{return ErrInvalidDoubleSignEvidence}
	}
	return nil
}

// Root returns a deterministic domain-separated commitment to all staking,
// unbonding, community-pool and issuance state.
func (s State) Root()(string,error){
	if err:=s.Validate();err!=nil{return "",err}
	governanceRoot,err:=s.Governance.Root();if err!=nil{return "",err}
	data:=[]byte("GENESIS-ECONOMIC-STATE-v4")
	data=appendBytes(data,[]byte(governanceRoot))
	data=appendUint64(data,s.Height)
	data=appendUint64(data,s.CommunityPool)
	data=appendUint64(data,s.MintedSupply)
	data=appendUint64(data,s.BurnedSupply)
	owners:=make([]string,0,len(s.Delegations))
	for owner:=range s.Delegations{owners=append(owners,owner)}
	sort.Strings(owners)
	data=appendUint64(data,uint64(len(owners)))
	for _,owner:=range owners{
		data=appendBytes(data,[]byte(owner))
		validators:=make([]string,0,len(s.Delegations[owner]))
		for validator:=range s.Delegations[owner]{validators=append(validators,validator)}
		sort.Strings(validators)
		data=appendUint64(data,uint64(len(validators)))
		for _,validator:=range validators{data=appendBytes(data,[]byte(validator));data=appendUint64(data,s.Delegations[owner][validator])}
	}
	commissionKeys:=make([]string,0,len(s.Commissions))
	for validator:=range s.Commissions{commissionKeys=append(commissionKeys,validator)}
	sort.Strings(commissionKeys)
	data=appendUint64(data,uint64(len(commissionKeys)))
	for _,validator:=range commissionKeys{data=appendBytes(data,[]byte(validator));data=appendUint64(data,uint64(s.Commissions[validator]))}
	unbondings:=append([]UnbondingEntry(nil),s.Unbondings...)
	sort.Slice(unbondings,func(i,j int)bool{
		a,b:=unbondings[i],unbondings[j]
		if a.Owner!=b.Owner{return a.Owner<b.Owner}
		ak,bk:=hex.EncodeToString(a.ValidatorPublicKey),hex.EncodeToString(b.ValidatorPublicKey)
		if ak!=bk{return ak<bk}
		if a.ReleaseHeight!=b.ReleaseHeight{return a.ReleaseHeight<b.ReleaseHeight}
		if a.CreatedHeight!=b.CreatedHeight{return a.CreatedHeight<b.CreatedHeight}
		return a.Amount<b.Amount
	})
	data=appendUint64(data,uint64(len(unbondings)))
	for _,entry:=range unbondings{
		data=appendBytes(data,[]byte(entry.Owner))
		data=appendBytes(data,entry.ValidatorPublicKey)
		data=appendUint64(data,entry.Amount)
		data=appendUint64(data,entry.CreatedHeight)
		data=appendUint64(data,entry.ReleaseHeight)
	}
	slashIDs:=make([]string,0,len(s.SlashRecords));for id:=range s.SlashRecords{slashIDs=append(slashIDs,id)};sort.Strings(slashIDs)
	data=appendUint64(data,uint64(len(slashIDs)))
	for _,id:=range slashIDs{record:=s.SlashRecords[id];data=appendBytes(data,[]byte(id));data=appendBytes(data,[]byte(record.ValidatorPublicKey));data=appendUint64(data,record.Height);data=appendUint64(data,record.Round);data=append(data,record.Step);data=appendUint64(data,record.TotalSlashed);data=appendUint64(data,record.Burned);data=appendUint64(data,record.Community);data=appendUint64(data,record.AppliedAtHeight);data=appendUint64(data,record.JailedUntilHeight)}
	jailKeys:=make([]string,0,len(s.JailedValidators));for key:=range s.JailedValidators{jailKeys=append(jailKeys,key)};sort.Strings(jailKeys)
	data=appendUint64(data,uint64(len(jailKeys)))
	for _,key:=range jailKeys{record:=s.JailedValidators[key];data=appendBytes(data,[]byte(key));data=appendBytes(data,[]byte(record.EvidenceID));data=appendUint64(data,record.JailedAtHeight);data=appendUint64(data,record.JailedUntilHeight);data=appendUint64(data,record.UnjailedAtHeight)}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}
