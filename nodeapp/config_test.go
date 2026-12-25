package nodeapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInitAndLoadBindConfigToGenesisFingerprint(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "node", "genesis.json")
	address := "0100000000000000000000000000000000000000000000000000000000000000"
	cfg := Config{
		ChainID: "config-fingerprint-test",
		DataDir: filepath.Join(dir, "data"),
		GenesisAllocations: map[string]uint64{address: 900},
		PoolCapacity: 100,
		DevMode: true,
	}
	if err := Init(configPath, cfg); err != nil { t.Fatal(err) }
	loaded, err := Load(configPath)
	if err != nil { t.Fatal(err) }
	if loaded.GenesisHash == "" { t.Fatal("genesis fingerprint was not written") }

	data, err := os.ReadFile(configPath)
	if err != nil { t.Fatal(err) }
	var altered Config
	if err := json.Unmarshal(data, &altered); err != nil { t.Fatal(err) }
	altered.GenesisAllocations[address]++
	data, err = json.Marshal(altered)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(configPath, data, 0600); err != nil { t.Fatal(err) }
	if _, err := Load(configPath); err != ErrInvalidConfig {
		t.Fatalf("configuration with altered genesis allocations was accepted: %v", err)
	}
}

func TestInitRejectsIncorrectExplicitGenesisFingerprint(t *testing.T) {
	cfg := Config{
		ChainID: "config-fingerprint-test",
		DataDir: filepath.Join(t.TempDir(), "data"),
		GenesisHash: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		GenesisAllocations: map[string]uint64{},
	}
	if err := Init(filepath.Join(t.TempDir(), "genesis.json"), cfg); err != ErrInvalidConfig {
		t.Fatalf("expected incorrect explicit fingerprint to be rejected, got %v", err)
	}
}

 
func TestConfigGenesisFingerprintCommitsInitialValidators(t *testing.T) {
	publicKey := "0200000000000000000000000000000000000000000000000000000000000000"
	cfg := Config{
		ChainID: "validator-config-test",
		DataDir: filepath.Join(t.TempDir(), "data"),
		GenesisAllocations: map[string]uint64{},
		GenesisValidators: []GenesisValidatorConfig{{PublicKey:publicKey, Power:5}},
		PoolCapacity: 100,
	}
	configPath := filepath.Join(t.TempDir(), "genesis.json")
	if err := Init(configPath, cfg); err != nil { t.Fatal(err) }
	loaded, err := Load(configPath)
	if err != nil { t.Fatal(err) }
	if loaded.GenesisHash == "" { t.Fatal("validator-set fingerprint missing") }
	validatorSet, err := loaded.InitialValidatorSet()
	if err != nil || validatorSet == nil { t.Fatalf("initial validator set was not constructed: set=%v err=%v", validatorSet, err) }
	loaded.GenesisValidators[0].Power++
	data, err := json.Marshal(loaded)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(configPath, data, 0600); err != nil { t.Fatal(err) }
	if _, err := Load(configPath); err != ErrInvalidConfig {
		t.Fatalf("configuration with altered validator power was accepted: %v", err)
	}
}

 
func TestNonDevelopmentConfigRequiresInitialValidators(t *testing.T) {
	cfg := Config{
		ChainID: "public-network-without-validators",
		DataDir: filepath.Join(t.TempDir(), "data"),
		GenesisAllocations: map[string]uint64{},
		DevMode: false,
	}
	if err := Init(filepath.Join(t.TempDir(), "genesis.json"), cfg); err != ErrInvalidConfig {
		t.Fatalf("non-development config without validators was accepted: %v", err)
	}
}
