package core

import (
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestGenesisFingerprintCommitsEconomicPolicy(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	allocations:=map[string]uint64{AccountID(pub):1000}
	validators:=[]GenesisValidator{{PublicKey:pub,Power:10}}
	policy:=economics.NoIssuancePolicy()
	first,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,validators,DefaultFeePolicy(),policy);if err!=nil{t.Fatal(err)}
	second,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,validators,DefaultFeePolicy(),policy);if err!=nil{t.Fatal(err)}
	if first!=second{t.Fatal("identical economic genesis config produced different hashes")}
	policy.UnbondingBlocks++
	changed,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,validators,DefaultFeePolicy(),policy);if err!=nil{t.Fatal(err)}
	if changed==first{t.Fatal("economic policy change did not change genesis fingerprint")}
	policy.DoubleSignJailBlocks=25
	jailChanged,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,validators,DefaultFeePolicy(),policy);if err!=nil{t.Fatal(err)}
	if jailChanged==changed{t.Fatal("double-sign jail duration was not committed into genesis fingerprint")}
}

func TestGenesisEconomicFingerprintRejectsInvalidPolicyAndSupply(t *testing.T){
	pub:=make([]byte,32);pub[0]=2
	allocations:=map[string]uint64{AccountID(pub):1000}
	policy:=economics.NoIssuancePolicy()
	policy.BlockReward=10
	if _,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,nil,DefaultFeePolicy(),policy);err==nil{t.Fatal("reward policy without maximum supply accepted")}
	policy.MaxSupply=1005
	if _,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,nil,DefaultFeePolicy(),policy);err==nil{t.Fatal("maximum supply without room for one configured reward accepted")}
	policy.MaxSupply=999
	if _,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,nil,DefaultFeePolicy(),policy);err==nil{t.Fatal("maximum supply below initial plus configured constraints accepted")}
	policy.MaxSupply=1100
	if _,err:=CalculateGenesisHashWithEconomicPolicy("genesis-economics-test",allocations,nil,DefaultFeePolicy(),policy);err!=nil{t.Fatalf("valid policy rejected: %v",err)}
}
