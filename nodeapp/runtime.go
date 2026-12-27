package nodeapp

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/mempool"
	"github.com/mahehasan69/genesis-core/p2p"
	"github.com/mahehasan69/genesis-core/economics"
)

type Runtime struct {
	Config Config
	Node *p2p.Node
	Service *p2p.Service
	Ledger *core.BoltLedger
	ValidatorSet *consensus.ValidatorSet
	Pool *mempool.Pool
	Economics *economics.Store
	ProducerPublicKey []byte
	Candidates *p2p.CandidateStore
	API *APIServer
	closeOnce sync.Once
	closeErr error
	cancel context.CancelFunc
	maintenance sync.WaitGroup
}

var ErrInsecureNodeKey = errors.New("node.key must be a regular file accessible only by its owner")

func readNodeKey(path string) (ed25519.PrivateKey,error) {
	info,err:=os.Lstat(path)
	if err!=nil{return nil,err}
	// Reject symlinks and permissive files. On Unix this prevents group/world
	// access; on platforms with ACLs operators must additionally protect the
	// data directory with native filesystem permissions.
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil,ErrInsecureNodeKey
	}
	raw,err:=os.ReadFile(path);if err!=nil{return nil,err}
	decoded,err:=hex.DecodeString(string(raw));if err!=nil || len(decoded)!=ed25519.PrivateKeySize{return nil,errors.New("node.key must contain a hex-encoded Ed25519 private key")}
	return ed25519.PrivateKey(decoded),nil
}

func Open(cfg Config) (*Runtime,error) {
	expectedGenesis,genesisErr:=calculateConfigGenesisHash(cfg)
	if genesisErr!=nil||cfg.GenesisHash==""||cfg.GenesisHash!=expectedGenesis{return nil,ErrInvalidConfig}
	if cfg.ChainID=="" || cfg.GenesisHash=="" || cfg.DataDir=="" {return nil,ErrInvalidConfig}
	genesisHash, hashErr := calculateConfigGenesisHash(cfg)
	if hashErr != nil || genesisHash != cfg.GenesisHash { return nil,ErrInvalidConfig }
	validatorSet, validatorErr := cfg.InitialValidatorSet()
	if validatorErr != nil { return nil,ErrInvalidConfig }
	key,err:=readNodeKey(filepath.Join(cfg.DataDir,"node.key"));if err!=nil{return nil,err}
	if cfg.ValidatorEnabled {
		if validatorSet==nil { return nil,consensus.ErrNotValidator }
		if _,ok:=validatorSet.Validator(key.Public().(ed25519.PublicKey));!ok { return nil,consensus.ErrNotValidator }
	}
	economicPolicy:=cfg.EconomicPolicy
	if economicPolicy.MaxValidators==0{economicPolicy=economics.NoIssuancePolicy()}
	initialValidators:=make([]core.GenesisValidator,0)
	if validatorSet!=nil{for _,validator:=range validatorSet.Validators(){initialValidators=append(initialValidators,core.GenesisValidator{PublicKey:append([]byte(nil),validator.PublicKey...),Power:validator.Power})}}
	ledger,err:=core.OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(filepath.Join(cfg.DataDir,"ledger.db"),cfg.ChainID,cfg.GenesisHash,cfg.GenesisAllocations,economicPolicy,initialValidators);if err!=nil{return nil,err}
	economicStore,err:=economics.OpenStoreWithPolicy(filepath.Join(cfg.DataDir,"economics.json"),economicPolicy);if err!=nil{_ = ledger.Close();return nil,err}
	feePolicy := core.DefaultFeePolicy()
	pool,err:=mempool.Open(filepath.Join(cfg.DataDir,"mempool.json"),cfg.PoolCapacity,func(tx core.Transaction) error {
		if (tx.Version != core.TransactionVersionChainBound && tx.Version != core.TransactionVersionEconomic && tx.Version != core.TransactionVersionGovernance && tx.Version != core.TransactionVersionEvidence) || tx.ChainID != cfg.ChainID { return core.ErrTransactionChainMismatch }
		return feePolicy.Validate(tx)
	});if err!=nil{_ = ledger.Close();return nil,err}
	node,err:=p2p.NewNodeWithGenesis(cfg.ChainID,cfg.GenesisHash,key,nil);if err!=nil{_ = ledger.Close();return nil,err}
	candidates,err:=p2p.NewCandidateStore(p2p.DefaultCandidateStoreOptions());if err!=nil{_ = node.Close();_ = ledger.Close();return nil,err}
	service,err:=p2p.NewService(p2p.ServiceConfig{Node:node,Pool:pool,Ledger:ledger,AcceptCandidate:func(block core.Block)error{
		return candidates.Add(cfg.ChainID,block,ledger.ValidateBlock)
	},AcceptBlock:func(block core.Block)error{
		if err:=ledger.ApplyBlock(block);err!=nil{return err}
		return pool.RemoveIncluded(block)
	}})
	if err!=nil{_ = node.Close();_ = ledger.Close();return nil,err}
	return &Runtime{Config:cfg,Node:node,Service:service,Ledger:ledger,Pool:pool,Economics:economicStore,ValidatorSet:validatorSet,Candidates:candidates,ProducerPublicKey:append([]byte(nil),key.Public().(ed25519.PublicKey)...)},nil
}

func (r *Runtime) Start(ctx context.Context) error {
	if err:=r.Node.Start(r.Config.ListenAddress);err!=nil{return err}
	if len(r.Config.Seeds)>0 {
		// Seeds may start later than this process. Maintenance retries failed dials.
		_ = r.Service.Bootstrap(r.Config.Seeds)
	}
	api:=NewAPIServer(r)
	if err:=api.Start(r.Config.APIAddress);err!=nil{_ = r.Node.Close();return err}
	r.API=api
	maintenanceCtx,cancel:=context.WithCancel(ctx)
	r.cancel=cancel
	r.maintenance.Add(1)
	go func(){defer r.maintenance.Done();_ = r.Service.RunPeerMaintenance(maintenanceCtx,r.Config.Seeds,5*time.Second,30*time.Second)}()
	return nil
}

func (r *Runtime) Close() error {
	r.closeOnce.Do(func(){
		if r.cancel!=nil {r.cancel()}
		if r.API!=nil {r.closeErr=errors.Join(r.closeErr,r.API.Close(context.Background()))}
		if r.Node!=nil {r.closeErr=errors.Join(r.closeErr,r.Node.Close())}
		r.maintenance.Wait()
		if r.Ledger!=nil {r.closeErr=errors.Join(r.closeErr,r.Ledger.Close())}
	})
	return r.closeErr
}
