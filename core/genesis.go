package core

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"sort"
)

var ErrInvalidGenesisConfig = errors.New("invalid genesis configuration")

type GenesisValidator struct {
	PublicKey []byte
	Power uint64
}

// CalculateValidatorSetFingerprint matches consensus.ValidatorSet.Fingerprint.
func CalculateValidatorSetFingerprint(validators []GenesisValidator)(string,error){
	if len(validators)==0||uint64(len(validators))>math.MaxUint32{return "",ErrInvalidGenesisConfig}
	items:=make([]GenesisValidator,len(validators));seen:=make(map[string]struct{},len(validators));var total uint64
	for i,v:=range validators{
		if len(v.PublicKey)!=32||v.Power==0||math.MaxUint64-total<v.Power{return "",ErrInvalidGenesisConfig}
		key:=string(v.PublicKey);if _,ok:=seen[key];ok{return "",ErrInvalidGenesisConfig};seen[key]=struct{}{}
		total+=v.Power;items[i]=GenesisValidator{PublicKey:append([]byte(nil),v.PublicKey...),Power:v.Power}
	}
	sort.Slice(items,func(i,j int)bool{return string(items[i].PublicKey)<string(items[j].PublicKey)})
	h:=sha256.New();var power [8]byte
	for _,v:=range items{_,_=h.Write(v.PublicKey);binary.BigEndian.PutUint64(power[:],v.Power);_,_=h.Write(power[:])}
	return hex.EncodeToString(h.Sum(nil)),nil
}

// CalculateGenesisHash returns a canonical, domain-separated commitment to a
// chain identifier and its initial account allocations.
func CalculateGenesisHash(chainID string, allocations map[string]uint64) (string, error) {
	return CalculateGenesisHashWithValidators(chainID, allocations, nil)
}

// CalculateGenesisHashWithValidators additionally commits to the initial
// validator set. Both allocations and validators are canonically sorted.
func CalculateGenesisHashWithValidators(chainID string, allocations map[string]uint64, validators []GenesisValidator) (string, error) {
	return CalculateGenesisHashWithValidatorsAndFeePolicy(chainID, allocations, validators, FeePolicy{})
}

// CalculateGenesisHashWithValidatorsAndFeePolicy commits the initial validator
// set and the exact transaction fee policy into network identity.
func CalculateGenesisHashWithValidatorsAndFeePolicy(chainID string, allocations map[string]uint64, validators []GenesisValidator, feePolicy FeePolicy) (string, error) {
	if chainID == "" || uint64(len(chainID)) > math.MaxUint32 ||
		uint64(len(allocations)) > math.MaxUint32 || uint64(len(validators)) > math.MaxUint32 {
		return "", ErrInvalidGenesisConfig
	}
	type allocation struct { address []byte; balance uint64 }
	items := make([]allocation, 0, len(allocations))
	var totalGenesisSupply uint64
	for address, balance := range allocations {
		if math.MaxUint64-totalGenesisSupply < balance { return "", ErrInvalidGenesisConfig }
		totalGenesisSupply += balance
		raw, err := hex.DecodeString(address)
		if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != address { return "", ErrInvalidGenesisConfig }
		items = append(items, allocation{address: raw, balance: balance})
	}
	sort.Slice(items, func(i, j int) bool { return string(items[i].address) < string(items[j].address) })
	validatorsCopy := make([]GenesisValidator, len(validators))
	var totalPower uint64
	for i, validator := range validators {
		if len(validator.PublicKey) != 32 || validator.Power == 0 || math.MaxUint64-totalPower < validator.Power {
			return "", ErrInvalidGenesisConfig
		}
		totalPower += validator.Power
		validatorsCopy[i] = GenesisValidator{PublicKey: append([]byte(nil), validator.PublicKey...), Power: validator.Power}
	}
	sort.Slice(validatorsCopy, func(i, j int) bool { return string(validatorsCopy[i].PublicKey) < string(validatorsCopy[j].PublicKey) })
	for i := 1; i < len(validatorsCopy); i++ {
		if string(validatorsCopy[i-1].PublicKey) == string(validatorsCopy[i].PublicKey) { return "", ErrInvalidGenesisConfig }
	}
	data := []byte("GENESIS-GENESIS-CONFIG-v10")
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(chainID)))
	data = append(data, size[:]...)
	data = append(data, []byte(chainID)...)
	data = append(data, []byte("GENESIS-ACCOUNT-MERKLE-v1")...)
	data = append(data, 0)
	data = append(data, []byte("GENESIS-TRANSACTION-MERKLE-v1")...)
	data = append(data, 0)
	data = append(data, []byte("GENESIS-RECEIPT-MERKLE-v2")...)
	data = append(data, 0)
	data = append(data, []byte("GENESIS-GOVERNANCE-STATE-v1")...)
	data = append(data, 0)
	data = append(data, []byte("GENESIS-ECONOMIC-STATE-v3")...)
	data = append(data, 0)
	data = append(data, []byte("GENESIS-INITIAL-VALIDATOR-SET-v1")...)
	data = append(data, 0)
	binary.BigEndian.PutUint32(size[:], uint32(len(items)))
	data = append(data, size[:]...)
	var amount [8]byte
	for _, item := range items {
		data = append(data, item.address...)
		binary.BigEndian.PutUint64(amount[:], item.balance)
		data = append(data, amount[:]...)
	}
	binary.BigEndian.PutUint32(size[:], uint32(len(validatorsCopy)))
	data = append(data, size[:]...)
	for _, validator := range validatorsCopy {
		data = append(data, validator.PublicKey...)
		binary.BigEndian.PutUint64(amount[:], validator.Power)
		data = append(data, amount[:]...)
	}
	for _, value := range []uint64{feePolicy.BaseFeePerUnit, feePolicy.MaxFeePerUnit, feePolicy.MaxTipPerUnit, feePolicy.MaxTotalFee} {
		binary.BigEndian.PutUint64(amount[:], value)
		data = append(data, amount[:]...)
	}
	if feePolicy.RequireFeeAware { data = append(data, 1) } else { data = append(data, 0) }
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
