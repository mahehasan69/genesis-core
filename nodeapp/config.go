package nodeapp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/economics"
)

var ErrInvalidConfig = errors.New("invalid Genesis node configuration")

type GenesisValidatorConfig struct {
	PublicKey string `json:"public_key"`
	Power uint64 `json:"power"`
}

type Config struct {
	ChainID string `json:"chain_id"`
	GenesisHash string `json:"genesis_hash"`
	GenesisValidators []GenesisValidatorConfig `json:"genesis_validators,omitempty"`
	DataDir string `json:"data_dir"`
	ListenAddress string `json:"listen_address"`
	APIAddress string `json:"api_address"`
	Seeds []string `json:"seeds,omitempty"`
	GenesisAllocations map[string]uint64 `json:"genesis_allocations"`
	PoolCapacity int `json:"pool_capacity"`
	DevMode bool `json:"dev_mode"`
	ValidatorEnabled bool `json:"validator_enabled,omitempty"`
	RoundTimeoutMS int `json:"round_timeout_ms,omitempty"`
	EconomicPolicy economics.Policy `json:"economic_policy,omitempty"`
}

func calculateConfigGenesisHash(cfg Config) (string, error) {
	if !cfg.DevMode && len(cfg.GenesisValidators) == 0 { return "", ErrInvalidConfig }
	validators := make([]core.GenesisValidator, 0, len(cfg.GenesisValidators))
	for _, validator := range cfg.GenesisValidators {
		publicKey, err := hex.DecodeString(validator.PublicKey)
		if err != nil || len(publicKey) != ed25519.PublicKeySize || hex.EncodeToString(publicKey) != validator.PublicKey {
			return "", ErrInvalidConfig
		}
		validators = append(validators, core.GenesisValidator{PublicKey:publicKey, Power:validator.Power})
	}
	var fingerprint string
	var err error
	if cfg.EconomicPolicy.MaxValidators==0 {
		fingerprint,err=core.CalculateGenesisHashWithValidatorsAndFeePolicy(cfg.ChainID,cfg.GenesisAllocations,validators,core.DefaultFeePolicy())
	} else {
		fingerprint,err=core.CalculateGenesisHashWithEconomicPolicy(cfg.ChainID,cfg.GenesisAllocations,validators,core.DefaultFeePolicy(),cfg.EconomicPolicy)
	}
	if err != nil { return "", ErrInvalidConfig }
	return fingerprint, nil
}

// InitialValidatorSet converts the genesis validator declarations into the
// canonical consensus validator set. Development-only configs may omit it.
func (cfg Config) InitialValidatorSet() (*consensus.ValidatorSet, error) {
	validators := make([]consensus.Validator, 0, len(cfg.GenesisValidators))
	for _, validator := range cfg.GenesisValidators {
		publicKey, err := hex.DecodeString(validator.PublicKey)
		if err != nil || len(publicKey) != ed25519.PublicKeySize || hex.EncodeToString(publicKey) != validator.PublicKey {
			return nil, ErrInvalidConfig
		}
		validators = append(validators, consensus.Validator{PublicKey:ed25519.PublicKey(publicKey), Power:validator.Power})
	}
	if len(validators) == 0 { return nil, nil }
	set, err := consensus.NewValidatorSet(validators)
	if err != nil { return nil, ErrInvalidConfig }
	return set, nil
}

func DefaultConfig(dataDir string) Config {
	return Config{ChainID:"genesis-local-v2",DataDir:dataDir,ListenAddress:"127.0.0.1:26656",APIAddress:"127.0.0.1:8545",PoolCapacity:10000,GenesisAllocations:map[string]uint64{},DevMode:true,EconomicPolicy:economics.NoIssuancePolicy()}
}

// Init creates a node identity and an explicit configuration. Genesis account
// allocations are supplied by the operator so every node can share one genesis.
func Init(configPath string, cfg Config) error {
	if cfg.ChainID=="" || cfg.DataDir=="" || configPath=="" || (cfg.RoundTimeoutMS!=0 && (cfg.RoundTimeoutMS<100 || cfg.RoundTimeoutMS>300000)) { return ErrInvalidConfig }
	if cfg.GenesisAllocations == nil { cfg.GenesisAllocations = map[string]uint64{} }
	if cfg.EconomicPolicy.MaxValidators==0 { cfg.EconomicPolicy=economics.NoIssuancePolicy() }
	if _,policyErr:=core.NewLedgerForChainWithEconomicPolicy(cfg.ChainID,cfg.GenesisAllocations,cfg.EconomicPolicy);policyErr!=nil{return policyErr}
	genesisHash, hashErr := calculateConfigGenesisHash(cfg)
	if hashErr != nil { return ErrInvalidConfig }
	if cfg.GenesisHash != "" && cfg.GenesisHash != genesisHash { return ErrInvalidConfig }
	cfg.GenesisHash = genesisHash
	if cfg.ListenAddress=="" { cfg.ListenAddress="127.0.0.1:26656" }
	if cfg.APIAddress=="" { cfg.APIAddress="127.0.0.1:8545" }
	if cfg.PoolCapacity<=0 { cfg.PoolCapacity=10000 }
	if cfg.GenesisAllocations==nil { cfg.GenesisAllocations=map[string]uint64{} }
	if err:=os.MkdirAll(cfg.DataDir,0700);err!=nil{return err}
	keyPath:=filepath.Join(cfg.DataDir,"node.key")
	if _,err:=os.Stat(keyPath);err==nil{return fmt.Errorf("node identity already exists at %s",keyPath)} else if !errors.Is(err,os.ErrNotExist){return err}
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{return err}
	if err=os.WriteFile(keyPath,[]byte(hex.EncodeToString(privateKey)),0600);err!=nil{return err}
	if err=os.MkdirAll(filepath.Dir(configPath),0700);err!=nil{return err}
	data,err:=json.MarshalIndent(cfg,"","  ");if err!=nil{return err}
	tmp:=configPath+".tmp"
	if err=os.WriteFile(tmp,data,0600);err!=nil{return err}
	if err=os.Rename(tmp,configPath);err!=nil{_ = os.Remove(tmp);return err}
	return nil
}

func Load(configPath string) (Config,error) {
	data,err:=os.ReadFile(configPath);if err!=nil{return Config{},err}
	var cfg Config
	if err=json.Unmarshal(data,&cfg);err!=nil{return Config{},err}
	if cfg.ChainID=="" || cfg.GenesisHash=="" || cfg.DataDir=="" || cfg.ListenAddress=="" || cfg.APIAddress=="" || cfg.PoolCapacity<=0 || (cfg.RoundTimeoutMS!=0 && (cfg.RoundTimeoutMS<100 || cfg.RoundTimeoutMS>300000)) {return Config{},ErrInvalidConfig}
	genesisHash, hashErr := calculateConfigGenesisHash(cfg)
	if hashErr != nil || genesisHash != cfg.GenesisHash { return Config{},ErrInvalidConfig }
	return cfg,nil
}
