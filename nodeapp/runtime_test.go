package nodeapp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/economics"
)

func TestTwoRuntimeNodesExchangeTransactionAndCommitBlock(t *testing.T) {
	walletPub,walletKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	allocations:=map[string]uint64{core.AccountID(walletPub):5000}

	firstCfg:=Config{ChainID:"runtime-integration-chain",DataDir:filepath.Join(t.TempDir(),"node-a"),ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",PoolCapacity:100,GenesisAllocations:allocations,DevMode:true}
	firstConfigPath:=filepath.Join(firstCfg.DataDir,"genesis.json")
	if err:=Init(firstConfigPath,firstCfg);err!=nil{t.Fatal(err)}
	firstCfg,err=Load(firstConfigPath);if err!=nil{t.Fatal(err)}
	first,err:=Open(firstCfg);if err!=nil{t.Fatal(err)}
	if first.Economics==nil{t.Fatal("runtime did not open economic state store")}
	initialEconomic,_,err:=first.Economics.Snapshot();if err!=nil{t.Fatal(err)}
	initialEconomicRoot,err:=initialEconomic.Root();if err!=nil{t.Fatal(err)}
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	if err:=first.Start(ctx);err!=nil{t.Fatal(err)}
	defer first.Close()

	secondCfg:=Config{ChainID:firstCfg.ChainID,DataDir:filepath.Join(t.TempDir(),"node-b"),ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",Seeds:[]string{first.Node.Addr()},PoolCapacity:100,GenesisAllocations:allocations,DevMode:true}
	secondConfigPath:=filepath.Join(secondCfg.DataDir,"genesis.json")
	if err:=Init(secondConfigPath,secondCfg);err!=nil{t.Fatal(err)}
	secondCfg,err=Load(secondConfigPath);if err!=nil{t.Fatal(err)}
	second,err:=Open(secondCfg);if err!=nil{t.Fatal(err)}
	if err:=second.Start(ctx);err!=nil{t.Fatal(err)}
	defer second.Close()

	waitUntil(t,"peer connection",func()bool{return first.Node.PeerCount()==1&&second.Node.PeerCount()==1})
	tx:=core.Transaction{Recipient:recipient,Amount:321,Nonce:1}
	if err:=tx.SignForChain(walletKey, firstCfg.ChainID, 1000, 2);err!=nil{t.Fatal(err)}
	body,err:=json.Marshal(tx);if err!=nil{t.Fatal(err)}
	response,err:=http.Post("http://"+second.API.Addr()+"/tx","application/json",bytes.NewReader(body));if err!=nil{t.Fatal(err)}
	if response.StatusCode!=http.StatusOK{t.Fatalf("transaction endpoint returned %s",response.Status)}
	response.Body.Close()

	response,err=http.Post("http://"+second.API.Addr()+"/produce","application/json",nil);if err!=nil{t.Fatal(err)}
	if response.StatusCode!=http.StatusOK{t.Fatalf("produce endpoint returned %s",response.Status)}
	response.Body.Close()

	waitUntil(t,"block propagation",func()bool{return first.Ledger.Height()==1&&second.Ledger.Height()==1})
	if first.Ledger.StateRoot()!=second.Ledger.StateRoot(){t.Fatal("runtime nodes reached different state roots")}
	if first.Ledger.Account(core.AccountID(recipient)).Balance!=321{t.Fatal("recipient balance was not applied")}
	waitUntil(t,"included transaction mempool cleanup",func()bool{return first.Pool.Len()==0&&second.Pool.Len()==0})

	if err:=first.Close();err!=nil{t.Fatal(err)}
	recovered,err:=Open(firstCfg);if err!=nil{t.Fatalf("reopen first node: %v",err)}
	defer recovered.Close()
	if recovered.Ledger.Height()!=1||recovered.Ledger.StateRoot()!=second.Ledger.StateRoot(){t.Fatal("node restart did not recover canonical state")}
	recoveredEconomic,_,err:=recovered.Economics.Snapshot();if err!=nil{t.Fatal(err)}
	recoveredEconomicRoot,err:=recoveredEconomic.Root();if err!=nil{t.Fatal(err)}
	if recoveredEconomicRoot!=initialEconomicRoot{t.Fatal("node restart changed experimental economic sidecar state")}
}

func waitUntil(t *testing.T,description string,check func()bool) {
	t.Helper()
	deadline:=time.Now().Add(15*time.Second)
	for time.Now().Before(deadline){if check(){return};time.Sleep(10*time.Millisecond)}
	t.Fatalf("timed out waiting for %s",description)
}


func TestRuntimeRejectsEconomicPolicyDriftAgainstExistingSidecar(t *testing.T){
	dir:=t.TempDir()
	cfg:=Config{ChainID:"runtime-policy-lock",DataDir:filepath.Join(dir,"node"),ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",PoolCapacity:10,GenesisAllocations:map[string]uint64{},DevMode:true}
	path:=filepath.Join(dir,"genesis.json")
	if err:=Init(path,cfg);err!=nil{t.Fatal(err)}
	cfg,err:=Load(path);if err!=nil{t.Fatal(err)}
	runtime,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	if err:=runtime.Close();err!=nil{t.Fatal(err)}
	cfg.EconomicPolicy.UnbondingBlocks++
	if _,err=Open(cfg);err!=ErrInvalidConfig{t.Fatalf("runtime accepted policy change without recomputing genesis fingerprint: %v",err)}
	cfg.GenesisHash,err=calculateConfigGenesisHash(cfg);if err!=nil{t.Fatal(err)}
	if _,err=Open(cfg);!errors.Is(err,core.ErrLedgerGenesisHashMismatch){t.Fatalf("runtime accepted changed genesis policy with existing ledger: %v",err)}
}

func TestRuntimeMempoolAcceptsSignedDoubleSignEvidence(t *testing.T){
	reporterPub,reporterKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	validatorPub,validatorKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	cfg:=Config{ChainID:"runtime-evidence-chain",DataDir:filepath.Join(t.TempDir(),"node"),ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",PoolCapacity:10,GenesisAllocations:map[string]uint64{core.AccountID(reporterPub):10000},DevMode:true}
	configPath:=filepath.Join(cfg.DataDir,"genesis.json")
	if err:=Init(configPath,cfg);err!=nil{t.Fatal(err)}
	cfg,err=Load(configPath);if err!=nil{t.Fatal(err)}
	runtime,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	defer runtime.Close()
	makeVote:=func(hash string)consensus.Vote{
		vote:=consensus.Vote{ChainID:cfg.ChainID,Height:1,Round:0,Step:consensus.Precommit,BlockHash:hash}
		if err:=consensus.SignVote(&vote,validatorKey);err!=nil{t.Fatal(err)}
		return vote
	}
	first:=makeVote(strings.Repeat("a",64));second:=makeVote(strings.Repeat("b",64))
	entries:=[]economics.ValidatorSetEntry{{PublicKey:append([]byte(nil),validatorPub...),Power:1}}
	fingerprint,err:=economics.CalculateValidatorSetFingerprint(entries);if err!=nil{t.Fatal(err)}
	evidence:=economics.DoubleSignEvidence{
		First:economics.SignedVoteEvidence{ChainID:first.ChainID,Height:first.Height,Round:first.Round,Step:uint8(first.Step),BlockHash:first.BlockHash,ValidatorPublicKey:validatorPub,Signature:first.Signature},
		Second:economics.SignedVoteEvidence{ChainID:second.ChainID,Height:second.Height,Round:second.Round,Step:uint8(second.Step),BlockHash:second.BlockHash,ValidatorPublicKey:validatorPub,Signature:second.Signature},
		ValidatorSet:entries,ValidatorSetFingerprint:fingerprint,
	}
	tx:=core.Transaction{Nonce:1}
	if err:=tx.SignDoubleSignReportForChain(reporterKey,cfg.ChainID,evidence,1000,0);err!=nil{t.Fatal(err)}
	if err:=runtime.Pool.Add(tx);err!=nil{t.Fatalf("runtime mempool rejected evidence report: %v",err)}
	if runtime.Pool.Len()!=1{t.Fatalf("expected one pending evidence transaction, got %d",runtime.Pool.Len())}
}

func TestReadNodeKeyRejectsPermissiveAndNonRegularFiles(t *testing.T) {
	dir:=t.TempDir()
	path:=filepath.Join(dir,"node.key")
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	if err=os.WriteFile(path,[]byte(hex.EncodeToString(privateKey)),0600);err!=nil{t.Fatal(err)}
	if _,err=readNodeKey(path);err!=nil{t.Fatalf("secure key rejected: %v",err)}
	if err=os.Chmod(path,0644);err!=nil{t.Fatal(err)}
	if _,err=readNodeKey(path);!errors.Is(err,ErrInsecureNodeKey){t.Fatalf("permissive key accepted: %v",err)}
	if err=os.Remove(path);err!=nil{t.Fatal(err)}
	if err=os.Mkdir(path,0700);err!=nil{t.Fatal(err)}
	if _,err=readNodeKey(path);!errors.Is(err,ErrInsecureNodeKey){t.Fatalf("directory accepted as key: %v",err)}
}

func TestRuntimeValidatorModeRequiresGenesisMembershipAndMatchingTransportKey(t *testing.T) {
	pub,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	cfg:=Config{
		ChainID:"runtime-validator-identity",
		DataDir:filepath.Join(t.TempDir(),"validator"),
		ListenAddress:"127.0.0.1:0",
		APIAddress:"127.0.0.1:0",
		PoolCapacity:10,
		GenesisAllocations:map[string]uint64{},
		GenesisValidators:[]GenesisValidatorConfig{{PublicKey:hex.EncodeToString(pub),Power:1}},
		ValidatorEnabled:true,
	}
	path:=filepath.Join(cfg.DataDir,"genesis.json")
	if err=Init(path,cfg);err!=nil{t.Fatal(err)}
	cfg,err=Load(path);if err!=nil{t.Fatal(err)}
	if _,err=Open(cfg);!errors.Is(err,consensus.ErrNotValidator){t.Fatalf("validator accepted unrelated transport identity: %v",err)}
	if err=os.WriteFile(filepath.Join(cfg.DataDir,"node.key"),[]byte(hex.EncodeToString(privateKey)),0600);err!=nil{t.Fatal(err)}
	runtime,err:=Open(cfg);if err!=nil{t.Fatalf("matching validator identity rejected: %v",err)}
	if runtime.Node.ID()!=hex.EncodeToString(pub){t.Fatal("transport identity does not match configured validator")}
	if err=runtime.Close();err!=nil{t.Fatal(err)}
}
