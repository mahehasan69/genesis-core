package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
	"github.com/mahehasan69/genesis-core/nodeapp"
)

func TestPBKDF2SHA256KnownVector(t *testing.T) {
	got:=hex.EncodeToString(pbkdf2SHA256("password",[]byte("salt"),1,32))
	want:="120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"
	if got!=want { t.Fatalf("PBKDF2 mismatch: %s",got) }
}

func TestEncryptedWalletRoundTripAndWrongPassword(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	data,address,err:=encryptWallet(privateKey,"correct horse battery staple")
	if err!=nil { t.Fatal(err) }
	if len(address)!=64 { t.Fatalf("unexpected wallet address: %s",address) }
	decrypted,err:=decryptWallet(data,"correct horse battery staple")
	if err!=nil { t.Fatal(err) }
	if !bytes.Equal(decrypted,privateKey) { t.Fatal("decrypted wallet key differs from original") }
	if _,err:=decryptWallet(data,"incorrect password");err==nil { t.Fatal("wrong wallet password was accepted") }
}

func TestEncryptedWalletRejectsTamperingAndMalformedFormat(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	data,_,err:=encryptWallet(privateKey,"correct horse battery staple")
	if err!=nil { t.Fatal(err) }
	var wallet encryptedWallet
	if err:=json.Unmarshal(data,&wallet);err!=nil { t.Fatal(err) }
	replacement:="0"
	if wallet.Ciphertext[0]=='0' { replacement="1" }
	wallet.Ciphertext=replacement+wallet.Ciphertext[1:]
	tampered,err:=json.Marshal(wallet)
	if err!=nil { t.Fatal(err) }
	if _,err:=decryptWallet(tampered,"correct horse battery staple");err==nil { t.Fatal("tampered wallet was accepted") }
	if _,err:=decryptWallet([]byte(`{"version":99}`),"correct horse battery staple");err==nil { t.Fatal("unsupported wallet format was accepted") }
}

func TestWalletFileUsesPrivatePermissionsAndRefusesOverwrite(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"wallet","wallet.json")
	if err:=writeWalletFile(path,[]byte("encrypted"));err!=nil { t.Fatal(err) }
	info,err:=os.Stat(path)
	if err!=nil { t.Fatal(err) }
	if info.Mode().Perm()!=0600 { t.Fatalf("wallet file mode is %o, want 600",info.Mode().Perm()) }
	if err:=writeWalletFile(path,[]byte("replacement"));err==nil { t.Fatal("wallet file overwrite was allowed") }
	data,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	if string(data)!="encrypted" { t.Fatal("existing wallet was modified") }
}

func TestWalletRequiresStrongPasswordLength(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	if _,_,err:=encryptWallet(privateKey,"short");err==nil { t.Fatal("short wallet password was accepted") }
}

 
func TestTransferAutomaticallyReadsChainNonceAndFeeQuote(t *testing.T) {
	password:="correct horse battery staple"
	t.Setenv("GENESIS_WALLET_PASSWORD",password)
	walletPublic,walletPrivate,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	recipient,_,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	walletData,_,err:=encryptWallet(walletPrivate,password)
	if err!=nil { t.Fatal(err) }
	keyPath:=filepath.Join(t.TempDir(),"wallet.json")
	if err:=os.WriteFile(keyPath,walletData,0600);err!=nil { t.Fatal(err) }
	var submitted core.Transaction
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		switch r.URL.Path {
		case "/status":
			_ = json.NewEncoder(w).Encode(map[string]string{"chain_id":"wallet-transfer-test"})
		case "/account":
			if r.URL.Query().Get("address")!=hex.EncodeToString(walletPublic) { t.Errorf("account query used wrong address") }
			_ = json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":5000,"nonce":7}})
		case "/fee-quote":
			var tx core.Transaction
			if err:=json.NewDecoder(r.Body).Decode(&tx);err!=nil { t.Error(err);http.Error(w,"bad tx",400);return }
			if err:=tx.Verify();err!=nil { t.Error(err);http.Error(w,"invalid signature",400);return }
			if tx.ChainID!="wallet-transfer-test" || tx.Nonce!=8 { t.Errorf("fee quote received wrong chain or nonce: %+v",tx) }
			_ = json.NewEncoder(w).Encode(core.FeeQuote{ResourceUnits:80,BaseFeePerUnit:1,EstimatedFee:80})
		case "/tx":
			if err:=json.NewDecoder(r.Body).Decode(&submitted);err!=nil { t.Error(err);http.Error(w,"bad tx",400);return }
			_ = json.NewEncoder(w).Encode(map[string]string{"status":"accepted"})
		default:
			http.NotFound(w,r)
		}
	}))
	defer server.Close()
	args:=[]string{"--key-file",keyPath,"--to",hex.EncodeToString(recipient),"--amount","100","--api",server.URL}
	if err:=transfer(args);err!=nil { t.Fatal(err) }
	if submitted.Nonce!=8 || submitted.ChainID!="wallet-transfer-test" || submitted.Amount!=100 { t.Fatalf("unexpected submitted transaction: %+v",submitted) }
	if err:=transfer(append(args,"--nonce=7"));err==nil { t.Fatal("stale manually supplied nonce was accepted") }
	selfArgs:=[]string{"--key-file",keyPath,"--to",hex.EncodeToString(walletPublic),"--amount","6000","--api",server.URL}
	if err:=transfer(selfArgs);err!=nil { t.Fatalf("self-transfer incorrectly counted transfer amount against available balance: %v",err) }
	if submitted.Recipient==nil || hex.EncodeToString(submitted.Recipient)!=hex.EncodeToString(walletPublic) { t.Fatal("self-transfer recipient was not preserved") }
	insufficientArgs:=[]string{"--key-file",keyPath,"--to",hex.EncodeToString(recipient),"--amount","6000","--api",server.URL}
	if err:=transfer(insufficientArgs);err==nil { t.Fatal("transfer exceeding balance plus fee was accepted") }
}

 
func TestOperatorQueryCommandsValidateAndCallNodeAPI(t *testing.T) {
	publicKey:=make([]byte,ed25519.PublicKeySize)
	publicKey[0]=1
	address:=hex.EncodeToString(publicKey)
	called:=false
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Method!=http.MethodGet || r.URL.Path!="/account" || r.URL.Query().Get("address")!=address {
			t.Errorf("unexpected account query: %s %s",r.Method,r.URL.String())
		}
		called=true
		w.Header().Set("Content-Type","application/json")
		_,_ = w.Write([]byte(`{"address":"`+address+`","account":{"balance":10,"nonce":1}}`))
	}))
	defer server.Close()
	if err:=run([]string{"account","--address",address,"--api",server.URL});err!=nil { t.Fatal(err) }
	if !called { t.Fatal("account query command did not call the node") }
	if err:=run([]string{"account","--address","bad","--api",server.URL});err==nil { t.Fatal("invalid account address was accepted") }
	if err:=run([]string{"transaction","--id","bad","--api",server.URL});err==nil { t.Fatal("invalid transaction ID was accepted") }
	if err:=blocksCommand([]string{"--from=0","--to=2000","--api",server.URL});err==nil { t.Fatal("unbounded block range was accepted") }
}

 
func TestAccountProofCommandVerifiesMerkleProofAndTrustedRoot(t *testing.T) {
	publicKey:=make([]byte,ed25519.PublicKeySize)
	publicKey[0]=9
	address:=hex.EncodeToString(publicKey)
	ledger:=core.NewLedger(map[string]uint64{address:321})
	proof,err:=ledger.AccountProof(address)
	if err!=nil { t.Fatal(err) }
	response:=map[string]any{"state_root":ledger.StateRoot(),"proof":proof}
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()
	args:=[]string{"--address",address,"--root",ledger.StateRoot(),"--api",server.URL}
	if err:=accountProofCommand(args);err!=nil { t.Fatalf("valid account proof was rejected: %v",err) }
	badProof:=proof
	badProof.Account.Balance++
	response["proof"]=badProof
	if err:=accountProofCommand([]string{"--address",address,"--api",server.URL});err==nil { t.Fatal("tampered account proof was accepted") }
	response["proof"]=proof
	if err:=accountProofCommand([]string{"--address",address,"--root",hex.EncodeToString(make([]byte,32)),"--api",server.URL});err==nil { t.Fatal("proof against an unexpected trusted root was accepted") }
}

 
func TestTransactionProofCommandVerifiesInclusionAndTrustedBlockHash(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	recipient,_,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	tx:=core.Transaction{Recipient:recipient,Amount:4,Nonce:1}
	if err:=tx.Sign(privateKey);err!=nil { t.Fatal(err) }
	block:=core.NewBlock(1,"parent",[]core.Transaction{tx})
	block.Hash=block.CalculateHash()
	proof,err:=block.TransactionProof(tx.ID())
	if err!=nil { t.Fatal(err) }
	response:=map[string]any{"header":block.Header(),"proof":proof}
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()
	args:=[]string{"--id",tx.ID(),"--block-hash",block.Hash,"--api",server.URL}
	if err:=transactionProofCommand(args);err!=nil { t.Fatalf("valid transaction proof was rejected: %v",err) }
	badProof:=proof
	badProof.Index++
	response["proof"]=badProof
	if err:=transactionProofCommand([]string{"--id",tx.ID(),"--api",server.URL});err==nil { t.Fatal("tampered transaction inclusion proof was accepted") }
	response["proof"]=proof
	if err:=transactionProofCommand([]string{"--id",tx.ID(),"--block-hash",hex.EncodeToString(make([]byte,32)),"--api",server.URL});err==nil { t.Fatal("proof for untrusted block hash was accepted") }
}

 
func TestReceiptProofCommandVerifiesCommittedReceiptStatus(t *testing.T) {
	sender,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	recipient,_,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	tx:=core.Transaction{Recipient:recipient,Amount:7,Nonce:1}
	if err:=tx.Sign(privateKey);err!=nil { t.Fatal(err) }
	ledger:=core.NewLedger(map[string]uint64{core.AccountID(sender):100})
	block,err:=(core.BlockProducer{Ledger:ledger}).Produce([]core.Transaction{tx},1)
	if err!=nil { t.Fatal(err) }
	if err:=ledger.ApplyBlock(block);err!=nil { t.Fatal(err) }
	proof,err:=block.ReceiptProof(tx.ID())
	if err!=nil { t.Fatal(err) }
	receipt:=block.Receipts[0]
	response:=map[string]any{"header":block.Header(),"receipt":receipt,"proof":proof}
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/receipt-proof" || r.URL.Query().Get("id")!=tx.ID(){t.Errorf("unexpected receipt proof request: %s",r.URL.String())}
		w.Header().Set("Content-Type","application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()
	args:=[]string{"--id",tx.ID(),"--block-hash",block.Hash,"--api",server.URL}
	if err:=receiptProofCommand(args);err!=nil { t.Fatalf("valid receipt proof rejected: %v",err) }
	bad:=proof;bad.Code=core.ReceiptCodeSelfTransfer
	response["proof"]=bad
	if err:=receiptProofCommand([]string{"--id",tx.ID(),"--api",server.URL});err==nil { t.Fatal("tampered receipt status proof accepted") }
	response["proof"]=proof
	altered:=receipt;altered.Amount++
	response["receipt"]=altered
	if err:=receiptProofCommand([]string{"--id",tx.ID(),"--api",server.URL});err==nil { t.Fatal("API receipt payload not matching proof was accepted") }
	response["receipt"]=receipt
	if err:=receiptProofCommand([]string{"--id",tx.ID(),"--block-hash",hex.EncodeToString(make([]byte,32)),"--api",server.URL});err==nil { t.Fatal("receipt proof for untrusted block hash accepted") }
}

func TestVerifyHeadersCommandChecksTrustedParentChain(t *testing.T) {
	genesis:=core.NewBlock(0,"",nil)
	genesis.GenesisStateRoot="trusted-genesis-state"
	genesis.Hash=genesis.CalculateHash()
	block:=core.NewBlock(1,genesis.Hash,nil)
	block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit
	block.Hash=block.CalculateHash()
	headers:=[]core.BlockHeader{block.Header()}
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		_ = json.NewEncoder(w).Encode(headers)
	}))
	defer server.Close()
	args:=[]string{"--from=1","--to=1","--trusted-height=0","--trusted-hash",genesis.Hash,"--api",server.URL}
	if err:=verifyHeadersCommand(args);err!=nil { t.Fatalf("valid header chain was rejected: %v",err) }
	bad:=headers[0]
	bad.PreviousHash="00"
	bad.Hash=bad.CalculateHash()
	headers[0]=bad
	if err:=verifyHeadersCommand(args);err==nil { t.Fatal("header chain with wrong parent was accepted") }
	if err:=verifyHeadersCommand([]string{"--from=1","--to=2000","--trusted-height=0","--trusted-hash",genesis.Hash,"--api",server.URL});err==nil { t.Fatal("unbounded header range was accepted") }
}


func TestInitCLIConfiguresEconomicPolicyAndGenesisFingerprint(t *testing.T){
	dir:=t.TempDir()
	configPath:=filepath.Join(dir,"genesis.json")
	dataDir:=filepath.Join(dir,"node")
	args:=[]string{"--config",configPath,"--data-dir",dataDir,"--chain-id","cli-economics-test","--max-supply","1000000","--block-reward","5","--community-tax-ppm","100000","--max-commission-ppm","200000","--unbonding-blocks","50","--governance-deposit","10","--governance-voting-blocks","20","--governance-quorum-ppm","500000","--governance-pass-ppm","600000","--governance-timelock-blocks","5","--double-sign-jail-blocks","100"}
	if err:=initNode(args);err!=nil{t.Fatal(err)}
	cfg,err:=nodeapp.Load(configPath);if err!=nil{t.Fatal(err)}
	if cfg.EconomicPolicy.BlockReward!=5||cfg.EconomicPolicy.MaxSupply!=1000000||cfg.EconomicPolicy.CommunityTaxPPM!=100000||cfg.EconomicPolicy.UnbondingBlocks!=50||cfg.EconomicPolicy.GovernanceDeposit!=10||cfg.EconomicPolicy.DoubleSignJailBlocks!=100{t.Fatalf("CLI economic policy was not saved: %+v",cfg.EconomicPolicy)}
}

func TestInitCLIRejectsEconomicPolicyIntegerOverflow(t *testing.T){
	dir:=t.TempDir()
	err:=initNode([]string{"--config",filepath.Join(dir,"genesis.json"),"--data-dir",filepath.Join(dir,"node"),"--slash-burn-ppm","4294967296"})
	if err==nil{t.Fatal("overflowing parts-per-million policy value accepted")}
}


func TestEconomicsCLIQueriesExperimentalStatusEndpoint(t *testing.T){
	called:=false
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Method!=http.MethodGet||r.URL.Path!="/economics/status"{t.Errorf("unexpected economics request: %s %s",r.Method,r.URL.Path)}
		called=true
		w.Header().Set("Content-Type","application/json")
		_,_=w.Write([]byte(`{"canonical":false,"integration_status":"experimental-sidecar"}`))
	}))
	defer server.Close()
	if err:=run([]string{"economics","--api",server.URL});err!=nil{t.Fatal(err)}
	if !called{t.Fatal("economics CLI did not query status endpoint")}
}


func TestStakingCLICommandsBuildChainBoundTransactions(t *testing.T) {
	password:="correct horse battery staple"
	t.Setenv("GENESIS_WALLET_PASSWORD",password)
	walletPublic,walletPrivate,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	validator,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	walletData,_,err:=encryptWallet(walletPrivate,password);if err!=nil{t.Fatal(err)}
	keyPath:=filepath.Join(t.TempDir(),"wallet.json")
	if err=os.WriteFile(keyPath,walletData,0600);err!=nil{t.Fatal(err)}
	for _,test:=range []struct{name string;action core.TransactionAction;amount uint64;balance uint64;wantRequired uint64}{
		{name:"bond",action:core.ActionBond,amount:100,balance:200,wantRequired:180},
		{name:"unbond",action:core.ActionUnbond,amount:1000,balance:100,wantRequired:80},
		{name:"withdraw",action:core.ActionWithdraw,amount:1000,balance:100,wantRequired:80},
		{name:"commission",action:core.ActionSetCommission,amount:100000,balance:100,wantRequired:80},
		{name:"commission-zero",action:core.ActionSetCommission,amount:0,balance:100,wantRequired:80},
	} {
		t.Run(test.name,func(t *testing.T){
			var submitted core.Transaction
			server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				w.Header().Set("Content-Type","application/json")
				switch r.URL.Path {
				case "/status":
					_ = json.NewEncoder(w).Encode(map[string]string{"chain_id":"staking-cli-test"})
				case "/account":
					if r.URL.Query().Get("address")!=hex.EncodeToString(walletPublic){t.Errorf("wrong wallet account queried")}
					_ = json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":test.balance,"nonce":7}})
				case "/fee-quote":
					var tx core.Transaction
					if err:=json.NewDecoder(r.Body).Decode(&tx);err!=nil{t.Error(err);http.Error(w,"bad tx",400);return}
					if err:=tx.Verify();err!=nil{t.Error(err);http.Error(w,"invalid tx",400);return}
					if tx.Version!=core.TransactionVersionEconomic||tx.Action!=test.action||tx.ChainID!="staking-cli-test"||tx.Nonce!=8{t.Errorf("incorrect staking transaction: %+v",tx)}
					_ = json.NewEncoder(w).Encode(core.FeeQuote{ResourceUnits:80,BaseFeePerUnit:1,EstimatedFee:80})
				case "/tx":
					if err:=json.NewDecoder(r.Body).Decode(&submitted);err!=nil{t.Error(err);http.Error(w,"bad tx",400);return}
					_ = json.NewEncoder(w).Encode(map[string]string{"status":"accepted"})
				default:http.NotFound(w,r)
				}
			}))
			defer server.Close()
			targetValidator:=validator;if test.action==core.ActionSetCommission{targetValidator=walletPublic}
			valueArg:="--amount";if test.action==core.ActionSetCommission{valueArg="--commission-ppm"}
			args:=[]string{"--key-file",keyPath,"--validator",hex.EncodeToString(targetValidator),valueArg,strconv.FormatUint(test.amount,10),"--api",server.URL}
			if err:=stakingAction(args,test.action);err!=nil{t.Fatal(err)}
			if submitted.Action!=test.action||submitted.Nonce!=8||submitted.Amount!=test.amount{t.Fatalf("wrong submitted staking transaction: %+v",submitted)}
			if test.balance<test.wantRequired{t.Fatal("test fixture does not cover balance requirement")}
		})
	}
}

func TestBondCLIRejectsInsufficientLiquidBalance(t *testing.T) {
	password:="correct horse battery staple"
	t.Setenv("GENESIS_WALLET_PASSWORD",password)
	_,walletPrivate,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	validator,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	walletData,_,err:=encryptWallet(walletPrivate,password);if err!=nil{t.Fatal(err)}
	keyPath:=filepath.Join(t.TempDir(),"wallet.json")
	if err=os.WriteFile(keyPath,walletData,0600);err!=nil{t.Fatal(err)}
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		switch r.URL.Path {
		case "/status": _=json.NewEncoder(w).Encode(map[string]string{"chain_id":"staking-cli-test"})
		case "/account": _=json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":100,"nonce":0}})
		case "/fee-quote": _=json.NewEncoder(w).Encode(core.FeeQuote{EstimatedFee:80})
		case "/tx": t.Error("insufficient bond unexpectedly submitted");http.Error(w,"unexpected",500)
		default:http.NotFound(w,r)
		}
	}))
	defer server.Close()
	err=stakingAction([]string{"--key-file",keyPath,"--validator",hex.EncodeToString(validator),"--amount","50","--api",server.URL},core.ActionBond)
	if err==nil{t.Fatal("bond requiring more than available balance was accepted")}
}



func TestGovernanceCLICommandsBuildSignedProposalAndVoteTransactions(t *testing.T) {
	password:="correct horse battery staple"
	t.Setenv("GENESIS_WALLET_PASSWORD",password)
	walletPublic,walletPrivate,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	walletData,_,err:=encryptWallet(walletPrivate,password);if err!=nil{t.Fatal(err)}
	keyPath:=filepath.Join(t.TempDir(),"wallet.json")
	if err=os.WriteFile(keyPath,walletData,0600);err!=nil{t.Fatal(err)}
	proposalID:=strings.Repeat("ab",32)
	for _,test:=range []struct{name string;action core.TransactionAction;args []string;wantPayload string;wantOption uint64;wantAmount uint64;wantError bool}{
		{name:"proposal",action:core.ActionSubmitProposal,args:[]string{"--payload","max-validators=80","--deposit","10"},wantPayload:"max-validators=80",wantAmount:10},
		{name:"proposal-default-deposit",action:core.ActionSubmitProposal,args:[]string{"--payload","max-validators=80"},wantPayload:"max-validators=80",wantAmount:20},
		{name:"proposal-below-network-minimum",action:core.ActionSubmitProposal,args:[]string{"--payload","max-validators=80","--deposit","10"},wantError:true},
		{name:"vote",action:core.ActionVote,args:[]string{"--proposal-id",proposalID,"--option","no"},wantOption:uint64(economics.VoteNo)},
	}{
		t.Run(test.name,func(t *testing.T){
			var submitted core.Transaction
			submittedToNode:=false
			server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				w.Header().Set("Content-Type","application/json")
				switch r.URL.Path{
				case "/status": _=json.NewEncoder(w).Encode(map[string]string{"chain_id":"governance-cli-test"})
				case "/economics/status": required:=uint64(20);if test.name=="proposal"{required=10};_=json.NewEncoder(w).Encode(map[string]uint64{"required_proposal_deposit":required})
				case "/account":
					if r.URL.Query().Get("address")!=hex.EncodeToString(walletPublic){t.Errorf("wrong governance wallet account")}
					_=json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":1000,"nonce":4}})
				case "/fee-quote":
					var tx core.Transaction;if err:=json.NewDecoder(r.Body).Decode(&tx);err!=nil{t.Error(err);return}
					if err:=tx.Verify();err!=nil{t.Error(err)}
					if tx.Version!=core.TransactionVersionGovernance||tx.Action!=test.action||tx.ChainID!="governance-cli-test"||tx.Nonce!=5{t.Errorf("wrong governance transaction: %+v",tx)}
					_=json.NewEncoder(w).Encode(core.FeeQuote{ResourceUnits:100,EstimatedFee:80})
				case "/tx":
					submittedToNode=true
					if err:=json.NewDecoder(r.Body).Decode(&submitted);err!=nil{t.Error(err);return}
					_=json.NewEncoder(w).Encode(map[string]string{"status":"accepted"})
				default:http.NotFound(w,r)
				}
			}))
			defer server.Close()
			args:=append([]string{"--key-file",keyPath,"--api",server.URL},test.args...)
			if err:=governanceAction(args,test.action);test.wantError{if err==nil{t.Fatal("below-minimum proposal deposit was accepted")};if submittedToNode{t.Fatal("below-minimum proposal was submitted")};return}else if err!=nil{t.Fatal(err)}
			if submitted.Action!=test.action||submitted.Nonce!=5||submitted.Version!=core.TransactionVersionGovernance{t.Fatalf("wrong submitted governance transaction: %+v",submitted)}
			if test.action==core.ActionSubmitProposal&&(string(submitted.Payload)!=test.wantPayload||submitted.Amount!=test.wantAmount){t.Fatalf("proposal payload/deposit mismatch: %+v",submitted)}
			if test.action==core.ActionVote&&submitted.Amount!=test.wantOption{t.Fatalf("vote option mismatch: %d",submitted.Amount)}
		})
	}
}

func TestUnjailCLIUsesWalletIdentityAndSubmitsZeroAmountAction(t *testing.T){
	password:="correct horse battery staple";t.Setenv("GENESIS_WALLET_PASSWORD",password)
	walletPublic,walletPrivate,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	walletData,_,err:=encryptWallet(walletPrivate,password);if err!=nil{t.Fatal(err)}
	keyPath:=filepath.Join(t.TempDir(),"wallet.json");if err=os.WriteFile(keyPath,walletData,0600);err!=nil{t.Fatal(err)}
	var submitted core.Transaction
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Type","application/json")
		switch r.URL.Path{
		case "/status": _=json.NewEncoder(w).Encode(map[string]string{"chain_id":"unjail-cli-test"})
		case "/account":
			if r.URL.Query().Get("address")!=hex.EncodeToString(walletPublic){t.Error("unjail queried a different account")}
			_=json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":1000,"nonce":4}})
		case "/fee-quote":
			var tx core.Transaction;if err:=json.NewDecoder(r.Body).Decode(&tx);err!=nil{t.Error(err);http.Error(w,"bad transaction",400);return}
			if err:=tx.Verify();err!=nil{t.Errorf("invalid unjail transaction: %v",err)}
			if tx.Action!=core.ActionUnjail||tx.Amount!=0||string(tx.Recipient)!=string(walletPublic){t.Errorf("unexpected unjail transaction: %+v",tx)}
			_=json.NewEncoder(w).Encode(core.FeeQuote{EstimatedFee:80})
		case "/tx": _=json.NewDecoder(r.Body).Decode(&submitted);_=json.NewEncoder(w).Encode(map[string]string{"status":"accepted"})
		default: http.NotFound(w,r)
		}
	}))
	defer server.Close()
	if err:=stakingAction([]string{"--key-file",keyPath,"--api",server.URL},core.ActionUnjail);err!=nil{t.Fatal(err)}
	if submitted.Action!=core.ActionUnjail||submitted.Amount!=0||submitted.Nonce!=5||string(submitted.Recipient)!=string(walletPublic){t.Fatalf("unexpected submitted unjail tx: %+v",submitted)}
}
