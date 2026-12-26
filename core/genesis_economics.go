package core

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"

	"github.com/mahehasan69/genesis-core/economics"
)

// CalculateGenesisHashWithEconomicPolicy commits the validated economic
// parameters alongside chain identity, allocations, validators and fee rules.
// Networks with different tokenomics therefore cannot share a genesis hash.
func CalculateGenesisHashWithEconomicPolicy(chainID string,allocations map[string]uint64,validators []GenesisValidator,feePolicy FeePolicy,policy economics.Policy)(string,error){
	var initialSupply uint64
	for _,balance:=range allocations{
		if math.MaxUint64-initialSupply<balance{return "",ErrInvalidGenesisConfig}
		initialSupply+=balance
	}
	if err:=policy.Validate(initialSupply);err!=nil{return "",ErrInvalidGenesisConfig}
	base,err:=CalculateGenesisHashWithValidatorsAndFeePolicy(chainID,allocations,validators,feePolicy)
	if err!=nil{return "",err}
	baseBytes,err:=hex.DecodeString(base);if err!=nil||len(baseBytes)!=32{return "",ErrInvalidGenesisConfig}
	data:=[]byte("GENESIS-GENESIS-ECONOMICS-v4")
	data=append(data,baseBytes...)
	data=append(data,[]byte(emptyEconomicStateRoot())...)
	data=append(data,0)
	values:=[]uint64{
		uint64(policy.MaxValidators),policy.MinSelfBond,policy.MaxPowerPerValidator,policy.UnbondingBlocks,
		uint64(policy.SlashDoubleSignPPM),uint64(policy.SlashDowntimePPM),uint64(policy.SlashBurnPPM),
		policy.BlockReward,uint64(policy.CommunityTaxPPM),uint64(policy.MaxCommissionPPM),policy.MaxSupply,
		policy.GovernanceDeposit,policy.GovernanceVotingBlocks,uint64(policy.GovernanceQuorumPPM),
		uint64(policy.GovernancePassPPM),policy.GovernanceTimelockBlocks,policy.DoubleSignJailBlocks,
	}
	var encoded [8]byte
	for _,value:=range values{binary.BigEndian.PutUint64(encoded[:],value);data=append(data,encoded[:]...)}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}
