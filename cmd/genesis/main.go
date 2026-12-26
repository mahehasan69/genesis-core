package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/nodeapp"
	"github.com/mahehasan69/genesis-core/economics"
)

func main() {
	if err:=run(os.Args[1:]);err!=nil {fmt.Fprintln(os.Stderr,"genesis:",err);os.Exit(1)}
}

func run(args []string) error {
	if len(args)==0 {usage();return nil}
	switch args[0] {
	case "init": return initNode(args[1:])
	case "start": return startNode(args[1:])
	case "status": return apiCommand(args[1:],"GET","/status")
	case "peers": return apiCommand(args[1:],"GET","/peers")
	case "sync": return apiCommand(args[1:],"POST","/sync")
	case "produce": return apiCommand(args[1:],"POST","/produce")
	case "fees": return apiCommand(args[1:],"GET","/fees")
	case "supply": return apiCommand(args[1:],"GET","/supply")
	case "economics": return apiCommand(args[1:],"GET","/economics/status")
	case "slash-records": return apiCommand(args[1:],"GET","/slashing/records")
	case "slash-record": return queryValueCommand(args[1:],"slash-record","/slashing/record","id","evidence ID",validateHashHex)
	case "account": return queryValueCommand(args[1:],"account","/account","address","address",validatePublicKeyHex)
	case "proof": return accountProofCommand(args[1:])
	case "tx-proof": return transactionProofCommand(args[1:])
	case "receipt-proof": return receiptProofCommand(args[1:])
	case "verify-headers": return verifyHeadersCommand(args[1:])
	case "verify-finality": return verifyFinalityCommand(args[1:])
	case "block": return queryValueCommand(args[1:],"block","/block","height","height",validateHeight)
	case "block-header": return queryValueCommand(args[1:],"block-header","/block-header","height","height",validateHeight)
	case "transaction": return queryValueCommand(args[1:],"transaction","/transaction","id","transaction ID",validateHashHex)
	case "receipt": return queryValueCommand(args[1:],"receipt","/receipt","id","transaction ID",validateHashHex)
	case "block-summary": return queryValueCommand(args[1:],"block-summary","/block-summary","height","height",validateHeight)
	case "blocks": return blocksCommand(args[1:])
	case "wallet": return createWallet(args[1:])
	case "transfer": return transfer(args[1:])
	case "bond": return stakingAction(args[1:],core.ActionBond)
	case "unbond": return stakingAction(args[1:],core.ActionUnbond)
	case "withdraw": return stakingAction(args[1:],core.ActionWithdraw)
	case "commission": return stakingAction(args[1:],core.ActionSetCommission)
	case "unjail": return stakingAction(args[1:],core.ActionUnjail)
	case "unjail": return stakingAction(args[1:],core.ActionUnjail)
	case "proposal": return governanceAction(args[1:],core.ActionSubmitProposal)
	case "vote": return governanceAction(args[1:],core.ActionVote)
	case "report-double-sign": return reportDoubleSign(args[1:])
	case "help","-h","--help": usage();return nil
	default: usage();return fmt.Errorf("unknown command %q",args[0])
	}
}

func usage() {
	fmt.Println("Genesis Core — experimental local node")
	fmt.Println("Commands: init, start, status, peers, sync, produce, fees, supply, economics, slash-records, slash-record, account, proof, tx-proof, receipt-proof, verify-headers, verify-finality, block, block-header, blocks, transaction, receipt, block-summary, wallet, transfer, bond, unbond, withdraw, commission, proposal, vote, report-double-sign, unjail")
	fmt.Println("Use 'genesis <command> -h' for command flags.")
}

func initNode(args []string) error {
	fs:=flag.NewFlagSet("init",flag.ContinueOnError)
	configPath:=fs.String("config","genesis.json","configuration file path")
	dataDir:=fs.String("data-dir","./genesis-data","node data directory")
	chainID:=fs.String("chain-id","genesis-local-v2","network chain identifier")
	listen:=fs.String("listen","127.0.0.1:26656","P2P listen address")
	api:=fs.String("api","127.0.0.1:8545","local HTTP API listen address")
	genesisAccount:=fs.String("genesis-account","","hex Ed25519 public key funded at genesis")
	genesisBalance:=fs.Uint64("genesis-balance",1000000,"genesis balance assigned to genesis-account")
	devMode:=fs.Bool("dev-mode",true,"enable unsafe local manual block production")
	seedList:=fs.String("seeds","","comma-separated static peer addresses")
	validatorList:=fs.String("validators","","comma-separated initial validator public keys in hex")
	validatorPower:=fs.Uint64("validator-power",1,"power assigned to each initial validator")
	maxValidators:=fs.Uint("max-validators",100,"maximum active validator count")
	minSelfBond:=fs.Uint64("min-self-bond",1,"minimum validator self-bond")
	maxPower:=fs.Uint64("max-validator-power",0,"maximum validator voting power; zero is uncapped")
	unbondingBlocks:=fs.Uint64("unbonding-blocks",100,"stake unbonding delay in blocks")
	slashDoubleSign:=fs.Uint("slash-double-sign-ppm",0,"double-sign penalty in parts per million")
	doubleSignJailBlocks:=fs.Uint64("double-sign-jail-blocks",0,"minimum blocks a double-sign offender must remain jailed; zero disables jailing")
	slashDowntime:=fs.Uint("slash-downtime-ppm",0,"downtime penalty in parts per million")
	slashBurn:=fs.Uint("slash-burn-ppm",500000,"fraction of slashed stake burned in parts per million")
	blockReward:=fs.Uint64("block-reward",0,"new tokens issued per block; zero disables issuance")
	communityTax:=fs.Uint("community-tax-ppm",0,"community share of block rewards in parts per million")
	maxCommission:=fs.Uint("max-commission-ppm",0,"maximum validator commission in parts per million")
	maxSupply:=fs.Uint64("max-supply",0,"maximum total token supply; required when block rewards are enabled")
	governanceDeposit:=fs.Uint64("governance-deposit",0,"minimum governance proposal deposit; zero disables governance")
	governanceVotingBlocks:=fs.Uint64("governance-voting-blocks",0,"governance voting period")
	governanceQuorum:=fs.Uint("governance-quorum-ppm",0,"governance quorum in parts per million")
	governancePass:=fs.Uint("governance-pass-ppm",0,"yes-vote threshold in parts per million")
	governanceTimelock:=fs.Uint64("governance-timelock-blocks",0,"delay between proposal close and activation")
	if err:=fs.Parse(args);err!=nil{return err}
	allocations:=map[string]uint64{}
	if *genesisAccount!="" {
		raw,err:=hex.DecodeString(*genesisAccount);if err!=nil || len(raw)!=ed25519.PublicKeySize{return errors.New("genesis-account must be a 32-byte hex public key")}
		if *genesisBalance==0{return errors.New("genesis-balance must be positive")}
		allocations[strings.ToLower(*genesisAccount)]=*genesisBalance
	}
	seeds:=[]string{}
	for _,seed:=range strings.Split(*seedList,","){if seed=strings.TrimSpace(seed);seed!=""{seeds=append(seeds,seed)}}
	validators:=[]nodeapp.GenesisValidatorConfig{}
	for _,value:=range strings.Split(*validatorList,",") {
		value=strings.ToLower(strings.TrimSpace(value))
		if value=="" { continue }
		raw,err:=hex.DecodeString(value)
		if err!=nil || len(raw)!=ed25519.PublicKeySize || *validatorPower==0 { return errors.New("validators must be 32-byte hex public keys and validator-power must be positive") }
		validators=append(validators,nodeapp.GenesisValidatorConfig{PublicKey:value,Power:*validatorPower})
	}
	for _,value:=range []uint{*maxValidators,*slashDoubleSign,*slashDowntime,*slashBurn,*communityTax,*maxCommission,*governanceQuorum,*governancePass}{
		if uint64(value)>uint64(^uint32(0)){return errors.New("economic policy parts-per-million values must fit uint32")}
	}
	economicPolicy:=economics.NoIssuancePolicy()
	economicPolicy.MaxValidators=uint32(*maxValidators)
	economicPolicy.MinSelfBond=*minSelfBond
	economicPolicy.MaxPowerPerValidator=*maxPower
	economicPolicy.UnbondingBlocks=*unbondingBlocks
	economicPolicy.SlashDoubleSignPPM=uint32(*slashDoubleSign)
	economicPolicy.DoubleSignJailBlocks=*doubleSignJailBlocks
	economicPolicy.SlashDowntimePPM=uint32(*slashDowntime)
	economicPolicy.SlashBurnPPM=uint32(*slashBurn)
	economicPolicy.BlockReward=*blockReward
	economicPolicy.CommunityTaxPPM=uint32(*communityTax)
	economicPolicy.MaxCommissionPPM=uint32(*maxCommission)
	economicPolicy.MaxSupply=*maxSupply
	economicPolicy.GovernanceDeposit=*governanceDeposit
	economicPolicy.GovernanceVotingBlocks=*governanceVotingBlocks
	economicPolicy.GovernanceQuorumPPM=uint32(*governanceQuorum)
	economicPolicy.GovernancePassPPM=uint32(*governancePass)
	economicPolicy.GovernanceTimelockBlocks=*governanceTimelock
	cfg:=nodeapp.Config{ChainID:*chainID,DataDir:*dataDir,ListenAddress:*listen,APIAddress:*api,Seeds:seeds,PoolCapacity:10000,GenesisAllocations:allocations,GenesisValidators:validators,DevMode:*devMode,EconomicPolicy:economicPolicy}
	if err:=nodeapp.Init(*configPath,cfg);err!=nil{return err}
	fmt.Printf("Initialized node configuration: %s\nData directory: %s\nChain ID: %s\nInitial validators: %d\nGenesis fingerprint: %s\n",*configPath,*dataDir,*chainID,len(cfg.GenesisValidators),cfg.GenesisHash)
	fmt.Println("Keep this node's node.key private. All nodes on the same network must use the same chain ID and genesis fingerprint.")
	return nil
}

func startNode(args []string) error {
	fs:=flag.NewFlagSet("start",flag.ContinueOnError)
	configPath:=fs.String("config","genesis.json","configuration file")
	if err:=fs.Parse(args);err!=nil{return err}
	cfg,err:=nodeapp.Load(*configPath);if err!=nil{return err}
	runtime,err:=nodeapp.Open(cfg);if err!=nil{return err}
	ctx,cancel:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
	defer cancel()
	if err=runtime.Start(ctx);err!=nil{_ = runtime.Close();return err}
	tip,_:=runtime.Ledger.BlockByHeight(runtime.Ledger.Height())
	fmt.Printf("Genesis node running\nNode ID: %s\nP2P: %s\nHTTP API: http://%s\nHeight: %d\nTip: %s\n",runtime.Node.ID(),runtime.Node.Addr(),cfg.APIAddress,runtime.Ledger.Height(),tip.Hash)
	fmt.Println("Press Ctrl+C to stop.")
	<-ctx.Done()
	return runtime.Close()
}

func verifyHeadersCommand(args []string) error {
	fs:=flag.NewFlagSet("verify-headers",flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	from:=fs.Uint64("from",1,"first header height to verify")
	to:=fs.Uint64("to",0,"last header height to verify")
	trustedHeight:=fs.Uint64("trusted-height",0,"height of independently trusted anchor")
	trustedHash:=fs.String("trusted-hash","","hash of independently trusted anchor")
	if err:=fs.Parse(args);err!=nil{return err}
	if err:=validateHashHex(*trustedHash);err!=nil{return fmt.Errorf("--trusted-hash %w",err)}
	if *to<*from || *to-*from>=core.MaxLedgerQueryRange{return errors.New("header range must be ascending and within the bounded query limit")}
	url:=strings.TrimRight(*api,"/")+"/block-headers?from="+strconv.FormatUint(*from,10)+"&to="+strconv.FormatUint(*to,10)
	var headers []core.BlockHeader
	if err:=apiJSON(url,http.MethodGet,nil,&headers);err!=nil{return err}
	if err:=core.VerifyHeaderChain(headers,*trustedHeight,*trustedHash);err!=nil{return err}
	fmt.Printf("Verified %d block headers from height %d through %d against trusted anchor %d.\n",len(headers),*from,*to,*trustedHeight)
	return nil
}

func transactionProofCommand(args []string) error {
	fs:=flag.NewFlagSet("tx-proof",flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	id:=fs.String("id","","transaction ID in lowercase hex")
	expectedBlockHash:=fs.String("block-hash","","optional trusted block hash in lowercase hex")
	if err:=fs.Parse(args);err!=nil{return err}
	if err:=validateHashHex(*id);err!=nil{return fmt.Errorf("--id %w",err)}
	if *expectedBlockHash!="" {if err:=validateHashHex(*expectedBlockHash);err!=nil{return fmt.Errorf("--block-hash %w",err)}}
	var response struct {
		Header core.BlockHeader `json:"header"`
		Proof core.TransactionMerkleProof `json:"proof"`
	}
	url:=strings.TrimRight(*api,"/")+"/transaction-proof?id="+*id
	if err:=apiJSON(url,http.MethodGet,nil,&response);err!=nil{return err}
	if *expectedBlockHash!="" && response.Header.Hash!=*expectedBlockHash {return errors.New("transaction proof block hash does not match trusted hash")}
	if !core.VerifyTransactionProof(response.Header,response.Proof) || response.Proof.TransactionID!=*id {return errors.New("node returned an invalid transaction inclusion proof")}
	data,err:=json.MarshalIndent(response,"","  ");if err!=nil{return err}
	_,err=os.Stdout.Write(append(data,'\n'))
	return err
}

func receiptProofCommand(args []string) error {
	fs:=flag.NewFlagSet("receipt-proof",flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	id:=fs.String("id","","transaction ID in lowercase hex")
	expectedBlockHash:=fs.String("block-hash","","optional trusted block hash in lowercase hex")
	if err:=fs.Parse(args);err!=nil{return err}
	if err:=validateHashHex(*id);err!=nil{return fmt.Errorf("--id %w",err)}
	if *expectedBlockHash!="" {if err:=validateHashHex(*expectedBlockHash);err!=nil{return fmt.Errorf("--block-hash %w",err)}}
	var response struct {
		Header core.BlockHeader `json:"header"`
		Receipt core.TransactionReceipt `json:"receipt"`
		Proof core.ReceiptMerkleProof `json:"proof"`
	}
	url:=strings.TrimRight(*api,"/")+"/receipt-proof?id="+*id
	if err:=apiJSON(url,http.MethodGet,nil,&response);err!=nil{return err}
	if *expectedBlockHash!="" && response.Header.Hash!=*expectedBlockHash {return errors.New("receipt proof block hash does not match trusted hash")}
	if response.Receipt.TransactionID!=*id || response.Receipt!=response.Proof.Receipt || !core.VerifyReceiptProof(response.Header,response.Proof) || response.Proof.TransactionID!=*id || response.Proof.Code!=response.Receipt.Code {return errors.New("node returned an invalid receipt inclusion proof")}
	data,err:=json.MarshalIndent(response,"","  ");if err!=nil{return err}
	_,err=os.Stdout.Write(append(data,'\n'))
	return err
}

func accountProofCommand(args []string) error {
	fs:=flag.NewFlagSet("proof",flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	address:=fs.String("address","","account public key in lowercase hex")
	expectedRoot:=fs.String("root","","optional trusted state root in lowercase hex")
	if err:=fs.Parse(args);err!=nil{return err}
	if err:=validatePublicKeyHex(*address);err!=nil{return fmt.Errorf("--address %w",err)}
	if *expectedRoot!="" {if err:=validateHashHex(*expectedRoot);err!=nil{return fmt.Errorf("--root %w",err)}}
	var response struct {
		StateRoot string `json:"state_root"`
		Proof core.AccountProof `json:"proof"`
	}
	url:=strings.TrimRight(*api,"/")+"/account-proof?address="+*address
	if err:=apiJSON(url,http.MethodGet,nil,&response);err!=nil{return err}
	if *expectedRoot!="" && response.StateRoot!=*expectedRoot {return errors.New("node state root does not match trusted root")}
	if !core.VerifyAccountProof(response.StateRoot,response.Proof) {return errors.New("node returned an invalid account membership proof")}
	data,err:=json.MarshalIndent(response,"","  ");if err!=nil{return err}
	_,err=os.Stdout.Write(append(data,'\n'))
	return err
}

func validatePublicKeyHex(value string) error {
	raw,err:=hex.DecodeString(value)
	if err!=nil || len(raw)!=ed25519.PublicKeySize || hex.EncodeToString(raw)!=value { return errors.New("must be a 32-byte lowercase hex public key") }
	return nil
}

func validateHashHex(value string) error {
	raw,err:=hex.DecodeString(value)
	if err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=value { return errors.New("must be a 32-byte lowercase hex hash") }
	return nil
}

func validateHeight(value string) error {
	if _,err:=strconv.ParseUint(value,10,64);err!=nil{return errors.New("must be an unsigned block height")}
	return nil
}

func queryValueCommand(args []string,command,route,queryName,flagName string,validate func(string)error) error {
	fs:=flag.NewFlagSet(command,flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	value:=fs.String(flagName,"","query value")
	if err:=fs.Parse(args);err!=nil{return err}
	if err:=validate(*value);err!=nil{return fmt.Errorf("--%s %w",flagName,err)}
	url:=strings.TrimRight(*api,"/")+route+"?"+queryName+"="+*value
	return requestJSON(url,http.MethodGet,nil,os.Stdout)
}

func blocksCommand(args []string) error {
	fs:=flag.NewFlagSet("blocks",flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	from:=fs.Uint64("from",0,"first block height")
	to:=fs.Uint64("to",0,"last block height")
	if err:=fs.Parse(args);err!=nil{return err}
	if *to<*from || *to-*from>=core.MaxLedgerQueryRange{return errors.New("block range must be ascending and within the bounded query limit")}
	url:=strings.TrimRight(*api,"/")+"/blocks?from="+strconv.FormatUint(*from,10)+"&to="+strconv.FormatUint(*to,10)
	return requestJSON(url,http.MethodGet,nil,os.Stdout)
}

func apiCommand(args []string,method,path string) error {
	fs:=flag.NewFlagSet(strings.TrimPrefix(path,"/"),flag.ContinueOnError)
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	if err:=fs.Parse(args);err!=nil{return err}
	return requestJSON(strings.TrimRight(*api,"/")+path,method,nil,os.Stdout)
}

func createWallet(args []string) error {
	fs:=flag.NewFlagSet("wallet",flag.ContinueOnError)
	keyPath:=fs.String("key-file","wallet.key","encrypted wallet file to create")
	passwordEnv:=fs.String("password-env","GENESIS_WALLET_PASSWORD","environment variable containing the wallet password (minimum 12 characters)")
	if err:=fs.Parse(args);err!=nil{return err}
	password,err:=passwordFromEnv(*passwordEnv);if err!=nil{return err}
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{return err}
	data,address,err:=encryptWallet(privateKey,password);if err!=nil{return err}
	if err=writeWalletFile(*keyPath,data);err!=nil{return err}
	fmt.Printf("Wallet address: %s\nEncrypted wallet saved to: %s\nKeep the password safe; it cannot be recovered. Back up the encrypted file securely.\n",address,*keyPath)
	return nil
}

func transfer(args []string) error {
	fs:=flag.NewFlagSet("transfer",flag.ContinueOnError)
	keyPath:=fs.String("key-file","wallet.key","encrypted wallet file")
	passwordEnv:=fs.String("password-env","GENESIS_WALLET_PASSWORD","environment variable containing the wallet password")
	to:=fs.String("to","","recipient public key in hex")
	amount:=fs.Uint64("amount",0,"transfer amount")
	nonce:=fs.Uint64("nonce",0,"next sender nonce")
	chainID:=fs.String("chain-id","","transaction signing chain identifier; empty reads the node's chain ID")
	feeCap:=fs.Uint64("fee-cap",1000,"maximum fee per resource unit")
	tip:=fs.Uint64("tip",0,"priority tip per resource unit")
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	if err:=fs.Parse(args);err!=nil{return err}
	if *to=="" || *amount==0{return errors.New("to and positive amount are required")}
	recipient,err:=hex.DecodeString(*to);if err!=nil || len(recipient)!=ed25519.PublicKeySize{return errors.New("to must be a 32-byte hex public key")}
	keyText,err:=os.ReadFile(*keyPath);if err!=nil{return err}
	password,err:=passwordFromEnv(*passwordEnv);if err!=nil{return err}
	privateKey,err:=decryptWallet(keyText,password);if err!=nil{return err}
	defer wipeBytes(privateKey)
	baseURL:=strings.TrimRight(*api,"/")
	if *chainID=="" {
		var status struct { ChainID string `json:"chain_id"` }
		if err=apiJSON(baseURL+"/status",http.MethodGet,nil,&status);err!=nil{return err}
		if status.ChainID=="" { return errors.New("node returned an empty chain ID") }
		*chainID=status.ChainID
	}
	publicKey:=privateKey.Public().(ed25519.PublicKey)
	var accountResponse struct { Account struct { Balance uint64 `json:"balance"`; Nonce uint64 `json:"nonce"` } `json:"account"` }
	if err=apiJSON(baseURL+"/account?address="+hex.EncodeToString(publicKey),http.MethodGet,nil,&accountResponse);err!=nil{return err}
	if accountResponse.Account.Nonce==^uint64(0){return errors.New("account nonce is exhausted")}
	nextNonce:=accountResponse.Account.Nonce+1
	if *nonce==0 { *nonce=nextNonce } else if *nonce!=nextNonce { return fmt.Errorf("provided nonce %d is stale or out of order; node expects %d",*nonce,nextNonce) }
	tx:=core.Transaction{Recipient:recipient,Amount:*amount,Nonce:*nonce}
	if err=tx.SignForChain(privateKey,*chainID,*feeCap,*tip);err!=nil{return err}
	body,err:=json.Marshal(tx);if err!=nil{return err}
	var quote core.FeeQuote
	if err=apiJSON(baseURL+"/fee-quote",http.MethodPost,body,&quote);err!=nil{return err}
	requiredBalance:=quote.EstimatedFee
	if hex.EncodeToString(publicKey)!=strings.ToLower(*to) {
		if ^uint64(0)-*amount<quote.EstimatedFee { return errors.New("transfer amount plus estimated fee overflows uint64") }
		requiredBalance+=*amount
	}
	if accountResponse.Account.Balance<requiredBalance {
		return fmt.Errorf("insufficient balance: transfer plus estimated fee requires %d; account has %d",requiredBalance,accountResponse.Account.Balance)
	}
	fmt.Printf("Chain: %s\nNonce: %d\nTransfer: %d\nEstimated fee: %d\nTransaction ID: %s\n",*chainID,*nonce,*amount,quote.EstimatedFee,tx.ID())
	return requestJSON(baseURL+"/tx",http.MethodPost,body,os.Stdout)
}


func stakingAction(args []string, action core.TransactionAction) error {
	command := map[core.TransactionAction]string{core.ActionBond:"bond",core.ActionUnbond:"unbond",core.ActionWithdraw:"withdraw",core.ActionSetCommission:"commission",core.ActionUnjail:"unjail"}[action]
	if command=="" { return errors.New("unsupported staking action") }
	fs:=flag.NewFlagSet(command,flag.ContinueOnError)
	keyPath:=fs.String("key-file","wallet.key","encrypted wallet file")
	passwordEnv:=fs.String("password-env","GENESIS_WALLET_PASSWORD","environment variable containing the wallet password")
	validatorText:=fs.String("validator","","validator public key in lowercase hex")
	valueFlag:="amount";valueHelp:="staking amount";if action==core.ActionSetCommission{valueFlag="commission-ppm";valueHelp="validator commission in parts per million"}
	amount:=fs.Uint64(valueFlag,0,valueHelp)
	nonce:=fs.Uint64("nonce",0,"next sender nonce")
	chainID:=fs.String("chain-id","","transaction signing chain identifier; empty reads the node's chain ID")
	feeCap:=fs.Uint64("fee-cap",1000,"maximum fee per resource unit")
	tip:=fs.Uint64("tip",0,"priority tip per resource unit")
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	if err:=fs.Parse(args);err!=nil{return err}
	if *amount==0&&action!=core.ActionSetCommission&&action!=core.ActionUnjail{return errors.New("positive amount is required")}
	if action==core.ActionUnjail&&*amount!=0{return errors.New("unjail does not accept an amount")}
	if action==core.ActionSetCommission&&*amount>1_000_000{return errors.New("commission must be between 0 and 1000000 ppm")}
	if action!=core.ActionUnjail||*validatorText!=""{if err:=validatePublicKeyHex(*validatorText);err!=nil{return fmt.Errorf("--validator %w",err)}}
	var validator []byte
	if *validatorText!=""{validator,_=hex.DecodeString(*validatorText)}
	keyText,err:=os.ReadFile(*keyPath);if err!=nil{return err}
	password,err:=passwordFromEnv(*passwordEnv);if err!=nil{return err}
	privateKey,err:=decryptWallet(keyText,password);if err!=nil{return err}
	defer wipeBytes(privateKey)
	baseURL:=strings.TrimRight(*api,"/")
	if *chainID=="" {
		var status struct{ChainID string `json:"chain_id"`}
		if err=apiJSON(baseURL+"/status",http.MethodGet,nil,&status);err!=nil{return err}
		if status.ChainID==""{return errors.New("node returned an empty chain ID")}
		*chainID=status.ChainID
	}
	publicKey:=privateKey.Public().(ed25519.PublicKey)
	if action==core.ActionUnjail {
		if *validatorText!=""&&!bytes.Equal(publicKey,validator){return errors.New("unjail can only be requested by the validator owner")}
		validator=append([]byte(nil),publicKey...);*validatorText=hex.EncodeToString(publicKey)
	}
	if action==core.ActionSetCommission&&!bytes.Equal(publicKey,validator){return errors.New("validator commission can only be changed by the validator owner")}
	var accountResponse struct{Account struct{Balance uint64 `json:"balance"`;Nonce uint64 `json:"nonce"`} `json:"account"`}
	if err=apiJSON(baseURL+"/account?address="+hex.EncodeToString(publicKey),http.MethodGet,nil,&accountResponse);err!=nil{return err}
	if accountResponse.Account.Nonce==^uint64(0){return errors.New("account nonce is exhausted")}
	expectedNonce:=accountResponse.Account.Nonce+1
	if *nonce==0{*nonce=expectedNonce}else if *nonce!=expectedNonce{return fmt.Errorf("provided nonce %d is stale or out of order; node expects %d",*nonce,expectedNonce)}
	tx:=core.Transaction{Recipient:validator,Amount:*amount,Nonce:*nonce}
	if err=tx.SignEconomicForChain(privateKey,*chainID,action,*feeCap,*tip);err!=nil{return err}
	body,err:=json.Marshal(tx);if err!=nil{return err}
	var quote core.FeeQuote
	if err=apiJSON(baseURL+"/fee-quote",http.MethodPost,body,&quote);err!=nil{return err}
	required:=quote.EstimatedFee
	if action==core.ActionBond {
		if ^uint64(0)-required<*amount{return errors.New("bond amount plus estimated fee overflows uint64")}
		required+=*amount
	}
	if accountResponse.Account.Balance<required{return fmt.Errorf("insufficient liquid balance: this action requires %d including fee; account has %d",required,accountResponse.Account.Balance)}
	valueLabel:="Amount";if action==core.ActionSetCommission{valueLabel="Commission PPM"}
	fmt.Printf("Chain: %s\nAction: %s\nValidator: %s\nNonce: %d\n%s: %d\nEstimated fee: %d\nTransaction ID: %s\n",*chainID,command,*validatorText,*nonce,valueLabel,*amount,quote.EstimatedFee,tx.ID())
	return requestJSON(baseURL+"/tx",http.MethodPost,body,os.Stdout)
}


func governanceAction(args []string,action core.TransactionAction)error{
	command:="proposal";if action==core.ActionVote{command="vote"}
	fs:=flag.NewFlagSet(command,flag.ContinueOnError)
	keyPath:=fs.String("key-file","wallet.key","encrypted wallet file")
	passwordEnv:=fs.String("password-env","GENESIS_WALLET_PASSWORD","environment variable containing wallet password")
	payloadText:=fs.String("payload","","proposal payload (opaque bytes encoded as UTF-8)")
	deposit:=fs.Uint64("deposit",0,"proposal deposit; zero uses the network-required amount")
	proposalIDText:=fs.String("proposal-id","","proposal ID in lowercase hex")
	optionText:=fs.String("option","yes","vote option: yes, no, abstain")
	nonce:=fs.Uint64("nonce",0,"next sender nonce")
	chainID:=fs.String("chain-id","","transaction signing chain identifier; empty reads node chain ID")
	feeCap:=fs.Uint64("fee-cap",1000,"maximum fee per resource unit")
	tip:=fs.Uint64("tip",0,"priority tip per resource unit")
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	if err:=fs.Parse(args);err!=nil{return err}
	if action==core.ActionSubmitProposal&&*payloadText==""{return errors.New("proposal requires a non-empty --payload")}
	keyText,err:=os.ReadFile(*keyPath);if err!=nil{return err}
	password,err:=passwordFromEnv(*passwordEnv);if err!=nil{return err}
	privateKey,err:=decryptWallet(keyText,password);if err!=nil{return err};defer wipeBytes(privateKey)
	baseURL:=strings.TrimRight(*api,"/")
	if action==core.ActionSubmitProposal{var economicsStatus struct{RequiredDeposit uint64 `json:"required_proposal_deposit"`};if err=apiJSON(baseURL+"/economics/status",http.MethodGet,nil,&economicsStatus);err!=nil{return err};if economicsStatus.RequiredDeposit==0{return errors.New("governance proposals are disabled by this network genesis policy")};if *deposit==0{*deposit=economicsStatus.RequiredDeposit}else if *deposit<economicsStatus.RequiredDeposit{return fmt.Errorf("proposal deposit %d is below the network minimum %d",*deposit,economicsStatus.RequiredDeposit)}}
	if *chainID==""{var status struct{ChainID string `json:"chain_id"`};if err=apiJSON(baseURL+"/status",http.MethodGet,nil,&status);err!=nil{return err};if status.ChainID==""{return errors.New("node returned an empty chain ID")};*chainID=status.ChainID}
	publicKey:=privateKey.Public().(ed25519.PublicKey)
	var account struct{Account struct{Balance uint64 `json:"balance"`;Nonce uint64 `json:"nonce"`} `json:"account"`}
	if err=apiJSON(baseURL+"/account?address="+hex.EncodeToString(publicKey),http.MethodGet,nil,&account);err!=nil{return err}
	if account.Account.Nonce==^uint64(0){return errors.New("account nonce is exhausted")}
	expected:=account.Account.Nonce+1;if *nonce==0{*nonce=expected}else if *nonce!=expected{return fmt.Errorf("provided nonce %d is stale or out of order; node expects %d",*nonce,expected)}
	tx:=core.Transaction{Nonce:*nonce}
	var proposalID string
	if action==core.ActionSubmitProposal{
		payload:=[]byte(*payloadText)
		if len(payload)>65536{return errors.New("proposal payload exceeds 65536 bytes")}
		if err=tx.SignGovernanceForChain(privateKey,*chainID,action,publicKey,*deposit,payload,*feeCap,*tip);err!=nil{return err}
		sum:=sha256.Sum256(payload);proposalID=hex.EncodeToString(sum[:])
	}else{
		raw,decodeErr:=hex.DecodeString(*proposalIDText);if decodeErr!=nil||len(raw)!=32||hex.EncodeToString(raw)!=*proposalIDText{return errors.New("--proposal-id must be 64 lowercase hexadecimal characters")}
		option:=economics.VoteYes
		switch strings.ToLower(*optionText){case "yes":option=economics.VoteYes;case "no":option=economics.VoteNo;case "abstain":option=economics.VoteAbstain;default:return errors.New("--option must be yes, no, or abstain")}
		if err=tx.SignGovernanceForChain(privateKey,*chainID,action,raw,uint64(option),nil,*feeCap,*tip);err!=nil{return err}
		proposalID=*proposalIDText
	}
	body,err:=json.Marshal(tx);if err!=nil{return err}
	var quote core.FeeQuote;if err=apiJSON(baseURL+"/fee-quote",http.MethodPost,body,&quote);err!=nil{return err}
	required:=quote.EstimatedFee
	if action==core.ActionSubmitProposal{if ^uint64(0)-required<*deposit{return errors.New("proposal deposit plus fee overflows uint64")};required+=*deposit}
	if account.Account.Balance<required{return fmt.Errorf("insufficient liquid balance: action requires %d including fee; account has %d",required,account.Account.Balance)}
	fmt.Printf("Chain: %s\nAction: %s\nProposal ID: %s\nNonce: %d\nEstimated fee: %d\nTransaction ID: %s\n",*chainID,command,proposalID,*nonce,quote.EstimatedFee,tx.ID())
	return requestJSON(baseURL+"/tx",http.MethodPost,body,os.Stdout)
}

func apiJSON(url,method string,body []byte,out any) error {
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
	req,err:=http.NewRequestWithContext(ctx,method,url,bytes.NewReader(body));if err!=nil{return err}
	if body!=nil{req.Header.Set("Content-Type","application/json")}
	resp,err:=http.DefaultClient.Do(req);if err!=nil{return err}
	defer resp.Body.Close()
	data,err:=io.ReadAll(io.LimitReader(resp.Body,1<<20));if err!=nil{return err}
	if resp.StatusCode<200 || resp.StatusCode>=300{return fmt.Errorf("node API returned %s: %s",resp.Status,strings.TrimSpace(string(data)))}
	if out!=nil {if err=json.Unmarshal(data,out);err!=nil{return fmt.Errorf("invalid node API response: %w",err)}}
	return nil
}

func requestJSON(url,method string,body []byte,out io.Writer) error {
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
	req,err:=http.NewRequestWithContext(ctx,method,url,bytes.NewReader(body));if err!=nil{return err}
	if body!=nil{req.Header.Set("Content-Type","application/json")}
	resp,err:=http.DefaultClient.Do(req);if err!=nil{return err}
	defer resp.Body.Close()
	data,err:=io.ReadAll(io.LimitReader(resp.Body,2<<20));if err!=nil{return err}
	if resp.StatusCode<200 || resp.StatusCode>=300{return fmt.Errorf("node API returned %s: %s",resp.Status,strings.TrimSpace(string(data)))}
	if len(data)>0 {var pretty bytes.Buffer;if json.Indent(&pretty,data,"","  ")==nil{_,err=pretty.WriteTo(out)}else{_,err=out.Write(data)};if err!=nil{return err}}
	_,err=fmt.Fprintln(out)
	return err
}

