package core

import (
	"encoding/hex"
	"testing"
)

func TestCalculateGenesisHashIsOrderIndependent(t *testing.T) {
	a := make([]byte, 32)
	b := make([]byte, 32)
	a[0], b[0] = 1, 2
	first := map[string]uint64{hex.EncodeToString(a): 100, hex.EncodeToString(b): 200}
	second := map[string]uint64{hex.EncodeToString(b): 200, hex.EncodeToString(a): 100}
	h1, err := CalculateGenesisHash("genesis-test", first)
	if err != nil { t.Fatal(err) }
	h2, err := CalculateGenesisHash("genesis-test", second)
	if err != nil { t.Fatal(err) }
	if h1 != h2 { t.Fatal("map iteration order changed genesis hash") }
}

func TestCalculateGenesisHashCommitsChainAndAllocations(t *testing.T) {
	address := make([]byte, 32)
	address[0] = 9
	alloc := map[string]uint64{hex.EncodeToString(address): 50}
	base, err := CalculateGenesisHash("chain-a", alloc)
	if err != nil { t.Fatal(err) }
	otherChain, _ := CalculateGenesisHash("chain-b", alloc)
	otherBalance, _ := CalculateGenesisHash("chain-a", map[string]uint64{hex.EncodeToString(address): 51})
	if base == otherChain || base == otherBalance { t.Fatal("genesis hash did not commit all configuration fields") }
}

func TestCalculateGenesisHashRejectsNonCanonicalAddresses(t *testing.T) {
	if _, err := CalculateGenesisHash("chain", map[string]uint64{"not-hex": 1}); err == nil {
		t.Fatal("invalid address accepted")
	}
	address := make([]byte, 32)
	address[0] = 1
	if _, err := CalculateGenesisHash("chain", map[string]uint64{hex.EncodeToString(address)[:1] + "A" + hex.EncodeToString(address)[2:]: 1}); err == nil {
		t.Fatal("non-canonical uppercase address accepted")
	}
}

 
func TestGenesisBlockHashCommitsInitialAccountState(t *testing.T) {
	left := NewLedger(map[string]uint64{"alice":100, "bob":200})
	right := NewLedger(map[string]uint64{"alice":100, "bob":201})
	leftGenesis := left.Blocks()[0]
	rightGenesis := right.Blocks()[0]
	if leftGenesis.GenesisStateRoot != left.StateRoot() { t.Fatal("genesis block does not commit the initial state root") }
	if leftGenesis.Hash == rightGenesis.Hash { t.Fatal("different genesis allocations produced the same genesis block hash") }
	if !leftGenesis.VerifyHash() || !rightGenesis.VerifyHash() { t.Fatal("genesis block hash verification failed") }
}

 
func TestGenesisHashCommitsCanonicalValidatorSet(t *testing.T) {
	pubA := make([]byte, 32)
	pubB := make([]byte, 32)
	pubA[0], pubB[0] = 3, 4
	validatorsA := []GenesisValidator{{PublicKey:pubA, Power:2}, {PublicKey:pubB, Power:3}}
	validatorsB := []GenesisValidator{{PublicKey:pubB, Power:3}, {PublicKey:pubA, Power:2}}
	h1, err := CalculateGenesisHashWithValidators("validator-genesis", nil, validatorsA)
	if err != nil { t.Fatal(err) }
	h2, err := CalculateGenesisHashWithValidators("validator-genesis", nil, validatorsB)
	if err != nil { t.Fatal(err) }
	if h1 != h2 { t.Fatal("validator ordering changed genesis fingerprint") }
	changedPower, err := CalculateGenesisHashWithValidators("validator-genesis", nil, []GenesisValidator{{PublicKey:pubA, Power:1}, {PublicKey:pubB, Power:3}})
	if err != nil { t.Fatal(err) }
	if h1 == changedPower { t.Fatal("validator power was not committed") }
	changedSet, err := CalculateGenesisHashWithValidators("validator-genesis", nil, []GenesisValidator{{PublicKey:pubA, Power:2}})
	if err != nil { t.Fatal(err) }
	if h1 == changedSet { t.Fatal("validator membership was not committed") }
}

func TestGenesisHashRejectsInvalidValidatorSet(t *testing.T) {
	key := make([]byte, 32)
	cases := [][]GenesisValidator{
		{{PublicKey:key, Power:0}},
		{{PublicKey:key, Power:1}, {PublicKey:key, Power:2}},
		{{PublicKey:key[:31], Power:1}},
	}
	for i, validators := range cases {
		if _, err := CalculateGenesisHashWithValidators("validator-genesis", nil, validators); err == nil {
			t.Fatalf("invalid validator set case %d was accepted", i)
		}
	}
}

 
func TestGenesisHashCommitsFeePolicy(t *testing.T) {
	policy := DefaultFeePolicy()
	first, err := CalculateGenesisHashWithValidatorsAndFeePolicy("fee-genesis", nil, nil, policy)
	if err != nil { t.Fatal(err) }
	policy.BaseFeePerUnit++
	second, err := CalculateGenesisHashWithValidatorsAndFeePolicy("fee-genesis", nil, nil, policy)
	if err != nil { t.Fatal(err) }
	if first == second { t.Fatal("fee policy change did not alter genesis fingerprint") }
}

 
func TestGenesisRejectsOverflowingInitialSupply(t *testing.T) {
	address := make([]byte, 32)
	allocations := map[string]uint64{
		hex.EncodeToString(address): ^uint64(0),
	}
	address[0] = 1
	allocations[hex.EncodeToString(address)] = 1
	if _, err := CalculateGenesisHash("overflow-genesis", allocations); err == nil {
		t.Fatal("overflowing genesis supply was accepted")
	}
}
