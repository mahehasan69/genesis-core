package nodeapp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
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

func TestFourIndependentValidatorRuntimesCommitOnlyCertifiedCandidate(t *testing.T) {
	const count=4
	keys:=make([]ed25519.PrivateKey,count)
	validators:=make([]consensus.Validator,count)
	declarations:=make([]GenesisValidatorConfig,count)
	for i:=0;i<count;i++ {
		pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		keys[i]=priv
		validators[i]=consensus.Validator{PublicKey:pub,Power:1}
		declarations[i]=GenesisValidatorConfig{PublicKey:hex.EncodeToString(pub),Power:1}
	}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	runtimes:=make([]*Runtime,count)
	ctx,cancel:=context.WithCancel(context.Background());defer cancel()
	for i:=0;i<count;i++ {
		cfg:=Config{
			ChainID:"four-runtime-validator-consensus",
			DataDir:filepath.Join(t.TempDir(),fmt.Sprintf("validator-%d",i)),
			ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",
			PoolCapacity:100,GenesisAllocations:map[string]uint64{},
			GenesisValidators:declarations,ValidatorEnabled:true,DevMode:false,
		}
		configPath:=filepath.Join(cfg.DataDir,"genesis.json")
		if err=Init(configPath,cfg);err!=nil{t.Fatalf("init validator %d: %v",i,err)}
		cfg,err=Load(configPath);if err!=nil{t.Fatalf("load validator %d: %v",i,err)}
		keyPath:=filepath.Join(cfg.DataDir,"node.key")
		if err=os.WriteFile(keyPath,[]byte(hex.EncodeToString(keys[i])),0600);err!=nil{t.Fatal(err)}
		if err=os.Chmod(keyPath,0600);err!=nil{t.Fatal(err)}
		runtimes[i],err=Open(cfg);if err!=nil{t.Fatalf("open validator runtime %d: %v",i,err)}
		if runtimes[i].Driver==nil||runtimes[i].Service==nil{t.Fatalf("validator %d did not install live consensus service",i)}
		if runtimes[i].Node.ID()!=hex.EncodeToString(keys[i].Public().(ed25519.PublicKey)){t.Fatalf("validator %d transport identity mismatch",i)}
		if err=runtimes[i].Start(ctx);err!=nil{t.Fatalf("start validator %d: %v",i,err)}
	}
	defer func(){for _,runtime:=range runtimes{_ = runtime.Close()}}()
	for i:=0;i<count;i++ {
		for j:=i+1;j<count;j++ {
			if err=runtimes[i].Node.Connect(runtimes[j].Node.Addr());err!=nil{t.Fatalf("connect validators %d and %d: %v",i,j,err)}
		}
	}
	waitUntil(t,"four validator mesh",func()bool{
		for _,runtime:=range runtimes{if runtime.Node.PeerCount()!=count-1{return false}}
		return true
	})
	proposer:=set.Proposer(1,0)
	proposerIndex:=-1
	for i,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerIndex=i;break}}
	if proposerIndex<0{t.Fatal("deterministic proposer not found")}
	block,err:=runtimes[proposerIndex].ProposePendingBlock();if err!=nil{t.Fatalf("propose candidate: %v",err)}
	waitUntil(t,"four certified validator commits",func()bool{
		for _,runtime:=range runtimes{if runtime.Ledger.Height()!=1{return false}}
		return true
	})
	for i,runtime:=range runtimes {
		committed,err:=runtime.Ledger.BlockByHeight(1);if err!=nil{t.Fatal(err)}
		if committed.Hash!=block.Hash{t.Fatalf("validator %d committed unexpected block %s",i,committed.Hash)}
		if runtime.Driver.Snapshot().CommittedHash!=block.Hash{t.Fatalf("validator %d durable driver did not record finality",i)}
		rawCertificate,storedHash,loadErr:=runtime.Ledger.LoadCommitCertificate(1);if loadErr!=nil{t.Fatalf("validator %d atomic finality record: %v",i,loadErr)}
		if storedHash!=committed.Hash{t.Fatalf("validator %d certificate record is bound to %s, want %s",i,storedHash,committed.Hash)}
		var certificate consensus.CommitCertificate
		if err=json.Unmarshal(rawCertificate,&certificate);err!=nil{t.Fatalf("validator %d decode atomic certificate: %v",i,err)}
		if err=certificate.Verify(set);err!=nil{t.Fatalf("validator %d invalid archived certificate: %v",i,err)}
		if runtime.Ledger.StateRoot()!=runtimes[0].Ledger.StateRoot(){t.Fatalf("validator %d state root diverged",i)}
		if runtime.Candidates.Len()!=0{t.Fatalf("validator %d retained committed candidate",i)}
	}
}

func TestValidatorRuntimeRecoversCertificateFirstCommitAfterCrash(t *testing.T) {
	const count=4
	keys:=make([]ed25519.PrivateKey,count)
	declarations:=make([]GenesisValidatorConfig,count)
	validators:=make([]consensus.Validator,count)
	for i:=0;i<count;i++ {
		pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		keys[i]=priv
		declarations[i]=GenesisValidatorConfig{PublicKey:hex.EncodeToString(pub),Power:1}
		validators[i]=consensus.Validator{PublicKey:pub,Power:1}
	}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	cfg:=Config{
		ChainID:"validator-crash-recovery-chain",
		DataDir:filepath.Join(t.TempDir(),"validator"),
		ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",
		PoolCapacity:100,GenesisAllocations:map[string]uint64{},
		GenesisValidators:declarations,ValidatorEnabled:true,DevMode:false,
	}
	configPath:=filepath.Join(cfg.DataDir,"genesis.json")
	if err=Init(configPath,cfg);err!=nil{t.Fatal(err)}
	cfg,err=Load(configPath);if err!=nil{t.Fatal(err)}
	keyPath:=filepath.Join(cfg.DataDir,"node.key")
	if err=os.WriteFile(keyPath,[]byte(hex.EncodeToString(keys[0])),0600);err!=nil{t.Fatal(err)}
	runtime,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	producer:=core.BlockProducer{Ledger:runtime.Ledger,ChainID:cfg.ChainID,ProducerPublicKey:runtime.ProducerPublicKey,FeePolicy:core.DefaultFeePolicy()}
	block,err:=producer.Produce(nil,time.Now().Unix());if err!=nil{t.Fatal(err)}
	if err=runtime.Candidates.Add(cfg.ChainID,block,runtime.Ledger.ValidateBlock);err!=nil{t.Fatal(err)}
	votes:=make([]consensus.Vote,0,3)
	for i:=0;i<3;i++ {
		vote:=consensus.Vote{ChainID:cfg.ChainID,Height:1,Round:0,Step:consensus.Precommit,BlockHash:block.Hash}
		if err=consensus.SignVote(&vote,keys[i]);err!=nil{t.Fatal(err)}
		votes=append(votes,vote)
	}
	certificate,err:=consensus.BuildCommitCertificate(votes,set,cfg.ChainID,1,0,block.Hash);if err!=nil{t.Fatal(err)}
	if err=persistCommitCertificate(runtime.finalityDir,certificate);err!=nil{t.Fatal(err)}
	// Simulate a crash after the certificate archive is durable but before the
	// canonical Bolt ledger transaction begins.
	if err=runtime.Close();err!=nil{t.Fatal(err)}
	recovered,err:=Open(cfg);if err!=nil{t.Fatalf("recover certificate-first commit: %v",err)}
	defer recovered.Close()
	if recovered.Ledger.Height()!=1{t.Fatalf("recovery height=%d, want 1",recovered.Ledger.Height())}
	committed,err:=recovered.Ledger.BlockByHeight(1);if err!=nil{t.Fatal(err)}
	if committed.Hash!=block.Hash{t.Fatalf("recovered wrong block %s",committed.Hash)}
	if recovered.Candidates.Len()!=0{t.Fatal("recovery retained already committed candidate")}
	if recovered.Driver==nil||recovered.Driver.Snapshot().Height!=2{t.Fatal("validator did not open the next height after recovery")}
}

func TestValidatorRuntimeAutomaticallyTimesOutAndRotatesProposer(t *testing.T) {
	const count=4
	keys:=make([]ed25519.PrivateKey,count)
	validators:=make([]consensus.Validator,count)
	declarations:=make([]GenesisValidatorConfig,count)
	for i:=0;i<count;i++ {
		pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		keys[i]=priv
		validators[i]=consensus.Validator{PublicKey:pub,Power:1}
		declarations[i]=GenesisValidatorConfig{PublicKey:hex.EncodeToString(pub),Power:1}
	}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	ctx,cancel:=context.WithCancel(context.Background());defer cancel()
	runtimes:=make([]*Runtime,count)
	for i:=0;i<count;i++ {
		cfg:=Config{ChainID:"automatic-round-scheduler",DataDir:filepath.Join(t.TempDir(),fmt.Sprintf("validator-%d",i)),ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",PoolCapacity:100,GenesisAllocations:map[string]uint64{},GenesisValidators:declarations,ValidatorEnabled:true,RoundTimeoutMS:1000}
		configPath:=filepath.Join(cfg.DataDir,"genesis.json")
		if err=Init(configPath,cfg);err!=nil{t.Fatal(err)}
		cfg,err=Load(configPath);if err!=nil{t.Fatal(err)}
		if err=os.WriteFile(filepath.Join(cfg.DataDir,"node.key"),[]byte(hex.EncodeToString(keys[i])),0600);err!=nil{t.Fatal(err)}
		if err=os.Chmod(filepath.Join(cfg.DataDir,"node.key"),0600);err!=nil{t.Fatal(err)}
		runtimes[i],err=Open(cfg);if err!=nil{t.Fatal(err)}
	}
	defer func(){for _,runtime:=range runtimes{_ = runtime.Close()}}()
	initialProposer:=set.Proposer(1,0)
	offline:=-1
	for i,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(initialProposer.PublicKey){offline=i;break}}
	if offline<0{t.Fatal("initial proposer not found")}
	// Keep the round-zero proposer offline. The remaining three validators
	// must independently time out, advance to round one, and elect a new proposer.
	active:=make([]*Runtime,0,count-1)
	for i,runtime:=range runtimes{if i==offline{continue};if err=runtime.Start(ctx);err!=nil{t.Fatal(err)};active=append(active,runtime)}
	for i:=0;i<len(active);i++{for j:=i+1;j<len(active);j++{if err=active[i].Node.Connect(active[j].Node.Addr());err!=nil{t.Fatal(err)}}}
	waitUntil(t,"three-validator mesh",func()bool{for _,runtime:=range active{if runtime.Node.PeerCount()!=2{return false}};return true})
	waitUntil(t,"automatic timeout quorum advances round",func()bool{for _,runtime:=range active{if runtime.Driver.Snapshot().Round<1{return false}};return true})
	waitUntil(t,"rotated proposer commits without manual API call",func()bool{for _,runtime:=range active{if runtime.Ledger.Height()!=1{return false}};return true})
	block,err:=active[0].Ledger.BlockByHeight(1);if err!=nil{t.Fatal(err)}
	for i,runtime:=range active {
		committed,readErr:=runtime.Ledger.BlockByHeight(1);if readErr!=nil||committed.Hash!=block.Hash{t.Fatalf("active validator %d did not converge on same block",i)}
		if runtime.Driver.Snapshot().Round<1{t.Fatalf("active validator %d lost round advancement",i)}
	}
}

func TestRoundTimeoutConfigurationBounds(t *testing.T) {
	for _,value:=range []int{1,99,300001} {
		cfg:=DefaultConfig(t.TempDir());cfg.RoundTimeoutMS=value
		if err:=Init(filepath.Join(cfg.DataDir,"genesis.json"),cfg);!errors.Is(err,ErrInvalidConfig){t.Fatalf("timeout %d accepted: %v",value,err)}
	}
}


func TestConflictingCertifiedFinalityPersistsFailClosedSafetyHalt(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"safety-halt.json")
	first:=&Runtime{safetyHaltPath:path}
	if err:=first.recordSafetyHalt(12,"canonical-hash","conflicting-certified-hash");!errors.Is(err,ErrSafetyHalted){t.Fatalf("expected safety halt, got %v",err)}
	if !first.SafetyHalted(){t.Fatal("runtime did not enter safety-halted state")}
	second:=&Runtime{safetyHaltPath:path}
	if err:=second.loadSafetyHalt();err!=nil{t.Fatal(err)}
	if !second.SafetyHalted(){t.Fatal("safety halt was not restored after restart")}
	if err:=second.Start(context.Background());!errors.Is(err,ErrSafetyHalted){t.Fatalf("restarted runtime did not fail closed: %v",err)}
}
