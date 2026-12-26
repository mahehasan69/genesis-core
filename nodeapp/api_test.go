package nodeapp

import (
	"context"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
)

func TestOperatorAPIRejectsNonLoopbackBind(t *testing.T) {
	api:=NewAPIServer(&Runtime{})
	if err:=api.Start("0.0.0.0:0");err==nil {
		_ = api.Close(nil)
		t.Fatal("expected unauthenticated API to reject a non-loopback bind")
	}
}

func TestOperatorAPIBindsLoopbackOnly(t *testing.T) {
	api:=NewAPIServer(&Runtime{})
	if err:=api.Start("127.0.0.1:0");err!=nil{t.Fatalf("loopback bind rejected: %v",err)}
	if api.Addr()==""{t.Fatal("API did not expose its bound address")}
	if err:=api.Close(context.Background());err!=nil{t.Fatal(err)}
}

 
func TestOperatorAPIReturnsConsensusFeeSchedule(t *testing.T) {
	api := NewAPIServer(&Runtime{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/fees", nil)
	api.handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("fee schedule endpoint returned %d", recorder.Code) }
	var policy core.FeePolicy
	if err := json.Unmarshal(recorder.Body.Bytes(), &policy); err != nil { t.Fatal(err) }
	if policy != core.DefaultFeePolicy() { t.Fatalf("API fee policy mismatch: %+v", policy) }
}

 
func TestOperatorAPIReturnsSupplyInvariant(t *testing.T) {
	ledger, err := core.OpenBoltLedger(filepath.Join(t.TempDir(),"ledger.db"), map[string]uint64{"genesis-account":123})
	if err != nil { t.Fatal(err) }
	defer ledger.Close()
	api := NewAPIServer(&Runtime{Ledger:ledger})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/supply", nil)
	api.handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("supply endpoint returned %d: %s", recorder.Code, recorder.Body.String()) }
	var summary core.SupplySummary
	if err := json.Unmarshal(recorder.Body.Bytes(), &summary); err != nil { t.Fatal(err) }
	if summary.InitialSupply != 123 || summary.CirculatingSupply != 123 || summary.BurnedSupply != 0 || !summary.InvariantValid {
		t.Fatalf("unexpected supply API result: %+v", summary)
	}
}

 
func TestReadOnlyChainQueryEndpoints(t *testing.T) {
	alice, aliceKey, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	bob, _, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	proposer, _, err := ed25519.GenerateKey(nil)
	if err != nil { t.Fatal(err) }
	chainID := "api-query-test"
	ledger, err := core.OpenBoltLedgerForChain(filepath.Join(t.TempDir(),"ledger.db"), chainID, map[string]uint64{core.AccountID(alice):10000})
	if err != nil { t.Fatal(err) }
	defer ledger.Close()
	tx := core.Transaction{Recipient:bob, Amount:12, Nonce:1}
	if err := tx.SignForChain(aliceKey, chainID, 1000, 1); err != nil { t.Fatal(err) }
	block, err := (core.BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:proposer,FeePolicy:core.DefaultFeePolicy()}).Produce([]core.Transaction{tx},1)
	if err != nil { t.Fatal(err) }
	if err := ledger.ApplyBlock(block); err != nil { t.Fatal(err) }
	api := NewAPIServer(&Runtime{Ledger:ledger,Config:Config{ChainID:chainID}})
	queries := []struct{path string; status int}{
		{"/account?address="+core.AccountID(bob),http.StatusOK},
		{"/account-proof?address="+core.AccountID(bob),http.StatusOK},
		{"/block?height=1",http.StatusOK},
		{"/block-header?height=1",http.StatusOK},
		{"/block-headers?from=1&to=1",http.StatusOK},
		{"/blocks?from=0&to=1",http.StatusOK},
		{"/blocks?from=0&to=2000",http.StatusBadRequest},
		{"/transaction?id="+tx.ID(),http.StatusOK},
		{"/transaction-proof?id="+tx.ID(),http.StatusOK},
		{"/receipt?id="+tx.ID(),http.StatusOK},
		{"/receipt-proof?id="+tx.ID(),http.StatusOK},
		{"/block-summary?height=1",http.StatusOK},
		{"/block?height=999",http.StatusNotFound},
		{"/account?address=bad",http.StatusBadRequest},
	}
	for _, query := range queries {
		recorder := httptest.NewRecorder()
		api.handler().ServeHTTP(recorder,httptest.NewRequest(http.MethodGet,query.path,nil))
		if recorder.Code != query.status { t.Errorf("%s returned %d, want %d: %s",query.path,recorder.Code,query.status,recorder.Body.String()) }
	}
	blockHeadersRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(blockHeadersRecorder,httptest.NewRequest(http.MethodGet,"/block-headers?from=1&to=1",nil))
	var blockHeaders []core.BlockHeader
	if err:=json.Unmarshal(blockHeadersRecorder.Body.Bytes(),&blockHeaders);err!=nil{t.Fatal(err)}
	genesisBlock,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	if blockHeadersRecorder.Code!=http.StatusOK || core.VerifyHeaderChain(blockHeaders,0,genesisBlock.Hash)!=nil { t.Fatal("block header range API returned an invalid chain") }
	headerRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(headerRecorder,httptest.NewRequest(http.MethodGet,"/block-header?height=1",nil))
	var compactHeader core.BlockHeader
	if err:=json.Unmarshal(headerRecorder.Body.Bytes(),&compactHeader);err!=nil{t.Fatal(err)}
	if headerRecorder.Code!=http.StatusOK || !compactHeader.VerifyHash() { t.Fatal("block header API returned an invalid header") }
	txProofRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(txProofRecorder,httptest.NewRequest(http.MethodGet,"/transaction-proof?id="+tx.ID(),nil))
	var txProofResponse struct { Header core.BlockHeader `json:"header"`; Proof core.TransactionMerkleProof `json:"proof"` }
	if err:=json.Unmarshal(txProofRecorder.Body.Bytes(),&txProofResponse);err!=nil{t.Fatal(err)}
	if txProofRecorder.Code!=http.StatusOK || !core.VerifyTransactionProof(txProofResponse.Header,txProofResponse.Proof) { t.Fatal("transaction proof API returned an invalid Merkle inclusion proof") }
	receiptProofRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(receiptProofRecorder,httptest.NewRequest(http.MethodGet,"/receipt-proof?id="+tx.ID(),nil))
	var receiptProofResponse struct { Header core.BlockHeader `json:"header"`; Receipt core.TransactionReceipt `json:"receipt"`; Proof core.ReceiptMerkleProof `json:"proof"` }
	if err:=json.Unmarshal(receiptProofRecorder.Body.Bytes(),&receiptProofResponse);err!=nil{t.Fatal(err)}
	if receiptProofRecorder.Code!=http.StatusOK || receiptProofResponse.Receipt.TransactionID!=tx.ID() || !core.VerifyReceiptProof(receiptProofResponse.Header,receiptProofResponse.Proof) { t.Fatal("receipt proof API returned an invalid Merkle inclusion proof") }
	proofRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(proofRecorder,httptest.NewRequest(http.MethodGet,"/account-proof?address="+core.AccountID(bob),nil))
	var proofResponse struct { StateRoot string `json:"state_root"`; Proof core.AccountProof `json:"proof"` }
	if err:=json.Unmarshal(proofRecorder.Body.Bytes(),&proofResponse);err!=nil{t.Fatal(err)}
	if proofRecorder.Code!=http.StatusOK || !core.VerifyAccountProof(proofResponse.StateRoot,proofResponse.Proof) { t.Fatal("account proof API returned an invalid Merkle proof") }
	body, err := json.Marshal(tx)
	if err != nil { t.Fatal(err) }
	quoteRecorder := httptest.NewRecorder()
	api.handler().ServeHTTP(quoteRecorder,httptest.NewRequest(http.MethodPost,"/fee-quote",bytes.NewReader(body)))
	if quoteRecorder.Code != http.StatusOK { t.Fatalf("fee quote returned %d: %s",quoteRecorder.Code,quoteRecorder.Body.String()) }
	var quote core.FeeQuote
	if err := json.Unmarshal(quoteRecorder.Body.Bytes(),&quote); err != nil { t.Fatal(err) }
	if quote.BaseFeePerUnit != core.DefaultFeePolicy().BaseFeePerUnit || quote.EstimatedFee==0 { t.Fatalf("unexpected fee quote: %+v",quote) }
	governanceTx:=core.Transaction{Nonce:1}
	if err:=governanceTx.SignGovernanceForChain(aliceKey,chainID,core.ActionSubmitProposal,alice,10,[]byte("proposal"),1000,0);err!=nil{t.Fatal(err)}
	governanceBody,err:=json.Marshal(governanceTx);if err!=nil{t.Fatal(err)}
	governanceQuoteRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(governanceQuoteRecorder,httptest.NewRequest(http.MethodPost,"/fee-quote",bytes.NewReader(governanceBody)))
	if governanceQuoteRecorder.Code!=http.StatusOK{t.Fatalf("governance fee quote returned %d: %s",governanceQuoteRecorder.Code,governanceQuoteRecorder.Body.String())}
	stakingTx:=core.Transaction{Recipient:bob,Amount:5,Nonce:1}
	if err:=stakingTx.SignEconomicForChain(aliceKey,chainID,core.ActionBond,1000,0);err!=nil{t.Fatal(err)}
	stakingBody,err:=json.Marshal(stakingTx);if err!=nil{t.Fatal(err)}
	stakingQuoteRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(stakingQuoteRecorder,httptest.NewRequest(http.MethodPost,"/fee-quote",bytes.NewReader(stakingBody)))
	if stakingQuoteRecorder.Code!=http.StatusOK{t.Fatalf("staking fee quote returned %d: %s",stakingQuoteRecorder.Code,stakingQuoteRecorder.Body.String())}
	lowFee := core.Transaction{Recipient:bob,Amount:1,Nonce:2}
	if err := lowFee.SignForChain(aliceKey,chainID,0,0); err != nil { t.Fatal(err) }
	lowBody, _ := json.Marshal(lowFee)
	lowRecorder := httptest.NewRecorder()
	api.handler().ServeHTTP(lowRecorder,httptest.NewRequest(http.MethodPost,"/fee-quote",bytes.NewReader(lowBody)))
	if lowRecorder.Code != http.StatusBadRequest { t.Fatalf("underpriced transaction fee quote returned %d",lowRecorder.Code) }
}


func TestEconomicStatusEndpointReportsCanonicalGovernanceSeparatelyFromLegacySidecar(t *testing.T){
	dir:=t.TempDir()
	store,err:=economics.OpenStore(filepath.Join(dir,"economics.json"));if err!=nil{t.Fatal(err)}
	validator:=make(ed25519.PublicKey,ed25519.PublicKeySize);validator[0]=1
	if err=store.Apply(func(staking economics.State,governance economics.GovernanceState)(economics.State,economics.GovernanceState,error){
		next,_,err:=staking.Bond("owner",validator,75);if err!=nil{return economics.State{},economics.GovernanceState{},err}
		next,err=next.AdvanceHeight(1);return next,governance,err
	});err!=nil{t.Fatal(err)}
	ledger,err:=core.OpenBoltLedger(filepath.Join(dir,"ledger.db"),nil);if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	api:=NewAPIServer(&Runtime{Economics:store,Ledger:ledger})
	recorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(recorder,httptest.NewRequest(http.MethodGet,"/economics/status",nil))
	if recorder.Code!=http.StatusOK{t.Fatalf("economics status returned %d: %s",recorder.Code,recorder.Body.String())}
	var response map[string]any
	if err=json.Unmarshal(recorder.Body.Bytes(),&response);err!=nil{t.Fatal(err)}
	if response["canonical_staking"]!=true||response["canonical_governance"]!=true||response["integration_status"]!="staking-and-governance-canonical"||response["bonded_stake"]!=float64(0)||response["height"]!=float64(0)||response["proposals"]!=float64(0)||response["legacy_sidecar_proposals"]!=float64(0){t.Fatalf("sidecar staking leaked into canonical status: %+v",response)}
}


func TestNodeStatusIncludesCanonicalEconomicStateRoot(t *testing.T){
	dir:=t.TempDir()
	configPath:=filepath.Join(dir,"genesis.json")
	cfg:=Config{ChainID:"economic-root-status",DataDir:filepath.Join(dir,"node"),ListenAddress:"127.0.0.1:0",APIAddress:"127.0.0.1:0",PoolCapacity:10,GenesisAllocations:map[string]uint64{},DevMode:true}
	if err:=Init(configPath,cfg);err!=nil{t.Fatal(err)}
	cfg,err:=Load(configPath);if err!=nil{t.Fatal(err)}
	runtime,err:=Open(cfg);if err!=nil{t.Fatal(err)}
	defer runtime.Close()
	recorder:=httptest.NewRecorder()
	NewAPIServer(runtime).handler().ServeHTTP(recorder,httptest.NewRequest(http.MethodGet,"/status",nil))
	if recorder.Code!=http.StatusOK{t.Fatalf("status endpoint returned %d: %s",recorder.Code,recorder.Body.String())}
	var status Status
	if err=json.Unmarshal(recorder.Body.Bytes(),&status);err!=nil{t.Fatal(err)}
	if status.EconomicStateRoot==""||status.EconomicStateRoot!=runtime.Ledger.EconomicStateRoot(){t.Fatal("status did not report canonical economic state root")}
}

func TestEconomicStatusReportsCanonicalStakingAfterBlockExecution(t *testing.T) {
	ownerPub,ownerPriv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	validatorPub,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	chainID:="canonical-staking-status"
	ledger,err:=core.OpenBoltLedgerForChain(filepath.Join(t.TempDir(),"ledger.db"),chainID,map[string]uint64{core.AccountID(ownerPub):1000})
	if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	tx:=core.Transaction{Recipient:validatorPub,Amount:50,Nonce:1}
	if err:=tx.SignEconomicForChain(ownerPriv,chainID,core.ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=(core.BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:core.DefaultFeePolicy()}).Produce([]core.Transaction{tx},1)
	if err!=nil{t.Fatal(err)}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	sidecar,err:=economics.OpenStore(filepath.Join(t.TempDir(),"governance.json"));if err!=nil{t.Fatal(err)}
	api:=NewAPIServer(&Runtime{Ledger:ledger,Economics:sidecar})
	recorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(recorder,httptest.NewRequest(http.MethodGet,"/economics/status",nil))
	if recorder.Code!=http.StatusOK{t.Fatalf("economics status returned %d: %s",recorder.Code,recorder.Body.String())}
	var response map[string]any
	if err:=json.Unmarshal(recorder.Body.Bytes(),&response);err!=nil{t.Fatal(err)}
	if response["canonical_staking"]!=true||response["canonical_governance"]!=true||response["bonded_stake"]!=float64(50)||response["height"]!=float64(1){
		t.Fatalf("canonical staking status is incorrect: %+v",response)
	}
	state,err:=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	root,err:=state.Root();if err!=nil{t.Fatal(err)}
	if response["staking_root"]!=root{t.Fatal("API staking root does not match canonical ledger state")}
}

func TestCanonicalGovernanceProposalQueryEndpoints(t *testing.T) {
	ownerPub,ownerPriv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	chainID:="governance-query-test"
	policy:=economics.NoIssuancePolicy()
	policy.GovernanceDeposit=10
	policy.GovernanceVotingBlocks=1
	policy.GovernanceQuorumPPM=1_000_000
	policy.GovernancePassPPM=1_000_000
	policy.GovernanceTimelockBlocks=1
	ledger,err:=core.OpenBoltLedgerForGenesisWithEconomicPolicy(filepath.Join(t.TempDir(),"ledger.db"),chainID,"",map[string]uint64{core.AccountID(ownerPub):10_000},policy)
	if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	producer:=core.BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:core.DefaultFeePolicy()}
	bond:=core.Transaction{Recipient:ownerPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(ownerPriv,chainID,core.ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=producer.Produce([]core.Transaction{bond},1);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	payload:=[]byte("max-validators=50")
	proposal:=core.Transaction{Nonce:2}
	if err:=proposal.SignGovernanceForChain(ownerPriv,chainID,core.ActionSubmitProposal,ownerPub,10,payload,1000,0);err!=nil{t.Fatal(err)}
	block,err=producer.Produce([]core.Transaction{proposal},2);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	sum:=sha256.Sum256(payload);id:=hex.EncodeToString(sum[:])
	api:=NewAPIServer(&Runtime{Ledger:ledger,Config:Config{ChainID:chainID}})
	listRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(listRecorder,httptest.NewRequest(http.MethodGet,"/governance/proposals",nil))
	if listRecorder.Code!=http.StatusOK{t.Fatalf("proposal list returned %d: %s",listRecorder.Code,listRecorder.Body.String())}
	badLimit:=httptest.NewRecorder();api.handler().ServeHTTP(badLimit,httptest.NewRequest(http.MethodGet,"/governance/proposals?limit=101",nil));if badLimit.Code!=http.StatusBadRequest{t.Fatalf("oversized proposal list limit returned %d",badLimit.Code)}
	var list struct{Proposals []economics.Proposal `json:"proposals"`;GovernanceRoot string `json:"governance_root"`}
	if err:=json.Unmarshal(listRecorder.Body.Bytes(),&list);err!=nil{t.Fatal(err)}
	if len(list.Proposals)!=1||list.Proposals[0].ID!=id||list.GovernanceRoot==""{t.Fatalf("unexpected canonical proposal list: %+v",list)}
	detailRecorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(detailRecorder,httptest.NewRequest(http.MethodGet,"/governance/proposal?id="+id,nil))
	if detailRecorder.Code!=http.StatusOK{t.Fatalf("proposal detail returned %d: %s",detailRecorder.Code,detailRecorder.Body.String())}
	var detail struct{Proposal economics.Proposal `json:"proposal"`;GovernanceRoot string `json:"governance_root"`}
	if err:=json.Unmarshal(detailRecorder.Body.Bytes(),&detail);err!=nil{t.Fatal(err)}
	if detail.Proposal.ID!=id||string(detail.Proposal.Payload)!=string(payload)||detail.GovernanceRoot!=list.GovernanceRoot{t.Fatalf("unexpected canonical proposal detail: %+v",detail)}
}

func TestSlashingRecordQueryAPIIsBoundedAndValidatesIDs(t *testing.T){
	ledger,err:=core.OpenBoltLedger(filepath.Join(t.TempDir(),"slashing-api.db"),map[string]uint64{})
	if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	api:=NewAPIServer(&Runtime{Ledger:ledger})
	list:=httptest.NewRecorder()
	api.handler().ServeHTTP(list,httptest.NewRequest(http.MethodGet,"/slashing/records",nil))
	if list.Code!=http.StatusOK{t.Fatalf("slashing records returned %d: %s",list.Code,list.Body.String())}
	var response struct{Total int `json:"total"`;Records []economics.SlashRecord `json:"records"`}
	if err:=json.Unmarshal(list.Body.Bytes(),&response);err!=nil{t.Fatal(err)}
	if response.Total!=0||len(response.Records)!=0{t.Fatalf("unexpected empty slashing response: %+v",response)}
	badLimit:=httptest.NewRecorder()
	api.handler().ServeHTTP(badLimit,httptest.NewRequest(http.MethodGet,"/slashing/records?limit=101",nil))
	if badLimit.Code!=http.StatusBadRequest{t.Fatalf("oversized limit returned %d",badLimit.Code)}
	badID:=httptest.NewRecorder()
	api.handler().ServeHTTP(badID,httptest.NewRequest(http.MethodGet,"/slashing/record?id=xyz",nil))
	if badID.Code!=http.StatusBadRequest{t.Fatalf("invalid evidence ID returned %d",badID.Code)}
}

func TestJailRecordQueryAPIIsBoundedAndValidatesValidatorKeys(t *testing.T){
	ledger,err:=core.OpenBoltLedger(filepath.Join(t.TempDir(),"jail-api.db"),map[string]uint64{})
	if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	api:=NewAPIServer(&Runtime{Ledger:ledger})
	list:=httptest.NewRecorder()
	api.handler().ServeHTTP(list,httptest.NewRequest(http.MethodGet,"/jail/records",nil))
	if list.Code!=http.StatusOK{t.Fatalf("jail records returned %d: %s",list.Code,list.Body.String())}
	var response struct{Total int `json:"total"`;Records []economics.JailRecord `json:"records"`}
	if err:=json.Unmarshal(list.Body.Bytes(),&response);err!=nil{t.Fatal(err)}
	if response.Total!=0||len(response.Records)!=0{t.Fatalf("unexpected empty jail response: %+v",response)}
	badLimit:=httptest.NewRecorder()
	api.handler().ServeHTTP(badLimit,httptest.NewRequest(http.MethodGet,"/jail/records?limit=101",nil))
	if badLimit.Code!=http.StatusBadRequest{t.Fatalf("oversized jail limit returned %d",badLimit.Code)}
	badKey:=httptest.NewRecorder()
	api.handler().ServeHTTP(badKey,httptest.NewRequest(http.MethodGet,"/jail/record?validator=xyz",nil))
	if badKey.Code!=http.StatusBadRequest{t.Fatalf("invalid validator key returned %d",badKey.Code)}
}

func TestStakeDerivedValidatorSetPreviewAPI(t *testing.T){
	ledger,err:=core.OpenBoltLedger(filepath.Join(t.TempDir(),"validator-preview.db"),map[string]uint64{})
	if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	api:=NewAPIServer(&Runtime{Ledger:ledger})
	recorder:=httptest.NewRecorder()
	api.handler().ServeHTTP(recorder,httptest.NewRequest(http.MethodGet,"/validator-set/preview",nil))
	if recorder.Code!=http.StatusOK{t.Fatalf("validator set preview returned %d: %s",recorder.Code,recorder.Body.String())}
	var response struct{ActivationHeight uint64 `json:"activation_height"`;Fingerprint string `json:"fingerprint"`;EligibleCount int `json:"eligible_count"`;Validators []map[string]any `json:"validators"`}
	if err:=json.Unmarshal(recorder.Body.Bytes(),&response);err!=nil{t.Fatal(err)}
	if response.ActivationHeight!=1||response.EligibleCount!=0||len(response.Validators)!=0||response.Fingerprint!=""{t.Fatalf("unexpected empty validator preview: %+v",response)}
}
