package nodeapp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
)

func TestValidatorRuntimeOpensAndRecoversValidatorSetHistory(t *testing.T) {
	pub, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	cfg := Config{
		ChainID: "runtime-validator-history",
		DataDir: filepath.Join(t.TempDir(), "validator"),
		ListenAddress: "127.0.0.1:0",
		APIAddress: "127.0.0.1:0",
		PoolCapacity: 10,
		GenesisAllocations: map[string]uint64{},
		GenesisValidators: []GenesisValidatorConfig{{PublicKey: hex.EncodeToString(pub), Power: 1}},
		ValidatorEnabled: true,
	}
	configPath := filepath.Join(cfg.DataDir, "genesis.json")
	if err = Init(configPath, cfg); err != nil { t.Fatal(err) }
	cfg, err = Load(configPath)
	if err != nil { t.Fatal(err) }
	keyPath := filepath.Join(cfg.DataDir, "node.key")
	if err = os.WriteFile(keyPath, []byte(hex.EncodeToString(privateKey)), 0600); err != nil { t.Fatal(err) }

	runtime, err := Open(cfg)
	if err != nil { t.Fatal(err) }
	if runtime.ValidatorHistory == nil { t.Fatal("validator runtime did not open durable validator-set history") }
	active, err := runtime.ValidatorHistory.SetForHeight(1)
	if err != nil || active.Fingerprint() != runtime.ValidatorSet.Fingerprint() {
		t.Fatalf("history did not expose genesis set at height 1: set=%v err=%v", active, err)
	}
	if runtime.Service.LastValidatorTransitionHeight() != 0 {
		t.Fatalf("service restored unexpected transition height %d", runtime.Service.LastValidatorTransitionHeight())
	}
	historyPath := filepath.Join(cfg.DataDir, "consensus", "validator-sets.json")
	if info, statErr := os.Stat(historyPath); statErr != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("history file missing or not owner-only: info=%v err=%v", info, statErr)
	}
	if err = runtime.Close(); err != nil { t.Fatal(err) }

	recovered, err := Open(cfg)
	if err != nil { t.Fatalf("reopen validator runtime: %v", err) }
	defer recovered.Close()
	recoveredSet, err := recovered.ValidatorHistory.SetForHeight(1)
	if err != nil || recoveredSet.Fingerprint() != runtime.ValidatorSet.Fingerprint() {
		t.Fatalf("runtime did not recover validator history: set=%v err=%v", recoveredSet, err)
	}
	if recovered.Driver == nil || recovered.Service == nil {
		t.Fatal("validator runtime did not restore consensus components with history")
	}
	_ = consensus.ErrValidatorSetHistory
}
