package nodeapp

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/mempool"
	"github.com/mahehasan69/genesis-core/economics"
)

const MaxGovernanceProposalOffset = 10000

type APIServer struct {
	runtime *Runtime
	server *http.Server
	listener net.Listener
}

type Status struct {
	ChainID string `json:"chain_id"`
	NodeID string `json:"node_id"`
	Height uint64 `json:"height"`
	TipHash string `json:"tip_hash"`
	StateRoot string `json:"state_root"`
	EconomicStateRoot string `json:"economic_state_root"`
	Peers int `json:"peers"`
	PendingTransactions int `json:"pending_transactions"`
	DevMode bool `json:"dev_mode"`
}

func NewAPIServer(runtime *Runtime) *APIServer { return &APIServer{runtime:runtime} }

func (a *APIServer) handler() http.Handler {
	mux:=http.NewServeMux()
	mux.HandleFunc("/health",func(w http.ResponseWriter,r *http.Request){if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return};writeJSON(w,map[string]string{"status":"ok"})})
	mux.HandleFunc("/status",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		height:=a.runtime.Ledger.Height();tip,err:=a.runtime.Ledger.BlockByHeight(height);if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		writeJSON(w,Status{ChainID:a.runtime.Config.ChainID,NodeID:a.runtime.Node.ID(),Height:height,TipHash:tip.Hash,StateRoot:a.runtime.Ledger.StateRoot(),EconomicStateRoot:a.runtime.Ledger.EconomicStateRoot(),Peers:a.runtime.Node.PeerCount(),PendingTransactions:a.runtime.Pool.Len(),DevMode:a.runtime.Config.DevMode})
	})
	mux.HandleFunc("/economics/status",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		if a.runtime.Ledger==nil{http.Error(w,"canonical ledger unavailable",http.StatusServiceUnavailable);return}
		staking,err:=a.runtime.Ledger.EconomicStateSnapshot()
		if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		stakingRoot,err:=staking.Root()
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		bonded,err:=staking.TotalBonded();if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		unbonding,err:=staking.TotalUnbonding();if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		governanceRoot,err:=staking.Governance.Root()
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		proposalCount:=len(staking.Governance.Proposals)
		legacyProposalCount:=0
		legacySidecarAvailable:=false
		if a.runtime.Economics!=nil{
			_,legacyGovernance,storeErr:=a.runtime.Economics.Snapshot()
			if storeErr==nil{legacySidecarAvailable=true;legacyProposalCount=len(legacyGovernance.Proposals)}
		}
		writeJSON(w,map[string]any{"canonical_staking":true,"canonical_governance":true,"integration_status":"staking-and-governance-canonical","height":a.runtime.Ledger.Height(),"staking_root":stakingRoot,"governance_root":governanceRoot,"bonded_stake":bonded,"unbonding_stake":unbonding,"community_pool":staking.CommunityPool,"minted_supply":staking.MintedSupply,"burned_supply":staking.BurnedSupply,"slashing_records":len(staking.SlashRecords),"jailed_validators":activeJailCount(staking.JailedValidators),"proposals":proposalCount,"legacy_sidecar_available":legacySidecarAvailable,"legacy_sidecar_proposals":legacyProposalCount,"required_proposal_deposit":a.runtime.Config.EconomicPolicy.GovernanceDeposit})
	})


	mux.HandleFunc("/slashing/records",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		limit:=50;offset:=0
		if raw:=r.URL.Query().Get("limit");raw!=""{parsed,parseErr:=strconv.Atoi(raw);if parseErr!=nil||parsed<1||parsed>100{http.Error(w,"limit must be between 1 and 100",http.StatusBadRequest);return};limit=parsed}
		if raw:=r.URL.Query().Get("offset");raw!=""{parsed,parseErr:=strconv.Atoi(raw);if parseErr!=nil||parsed<0||parsed>MaxGovernanceProposalOffset{http.Error(w,"invalid slashing record offset",http.StatusBadRequest);return};offset=parsed}
		state,err:=a.runtime.Ledger.EconomicStateSnapshot();if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		ids:=make([]string,0,len(state.SlashRecords));for id:=range state.SlashRecords{ids=append(ids,id)};sort.Strings(ids)
		total:=len(ids);if offset>total{offset=total};end:=offset+limit;if end>total{end=total}
		records:=make([]economics.SlashRecord,0,end-offset);for _,id:=range ids[offset:end]{records=append(records,state.SlashRecords[id])}
		writeJSON(w,map[string]any{"height":state.Height,"total":total,"offset":offset,"limit":limit,"records":records})
	})
	mux.HandleFunc("/slashing/record",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		id:=r.URL.Query().Get("id");raw,decodeErr:=hex.DecodeString(id);if decodeErr!=nil||len(raw)!=32||hex.EncodeToString(raw)!=id{http.Error(w,"invalid evidence ID",http.StatusBadRequest);return}
		state,err:=a.runtime.Ledger.EconomicStateSnapshot();if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		record,ok:=state.SlashRecords[id];if !ok{http.Error(w,"slashing record not found",http.StatusNotFound);return}
		writeJSON(w,map[string]any{"height":state.Height,"record":record})
	})
	mux.HandleFunc("/jail/records",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		limit:=50;offset:=0
		if raw:=r.URL.Query().Get("limit");raw!=""{parsed,parseErr:=strconv.Atoi(raw);if parseErr!=nil||parsed<1||parsed>100{http.Error(w,"limit must be between 1 and 100",http.StatusBadRequest);return};limit=parsed}
		if raw:=r.URL.Query().Get("offset");raw!=""{parsed,parseErr:=strconv.Atoi(raw);if parseErr!=nil||parsed<0||parsed>MaxGovernanceProposalOffset{http.Error(w,"invalid jail record offset",http.StatusBadRequest);return};offset=parsed}
		state,err:=a.runtime.Ledger.EconomicStateSnapshot();if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		keys:=make([]string,0,len(state.JailedValidators));for key:=range state.JailedValidators{keys=append(keys,key)};sort.Strings(keys)
		total:=len(keys);if offset>total{offset=total};end:=offset+limit;if end>total{end=total}
		records:=make([]economics.JailRecord,0,end-offset);for _,key:=range keys[offset:end]{records=append(records,state.JailedValidators[key])}
		writeJSON(w,map[string]any{"height":state.Height,"total":total,"offset":offset,"limit":limit,"records":records})
	})
	mux.HandleFunc("/jail/record",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		validator:=r.URL.Query().Get("validator");raw,decodeErr:=hex.DecodeString(validator);if decodeErr!=nil||len(raw)!=ed25519.PublicKeySize||hex.EncodeToString(raw)!=validator{http.Error(w,"invalid validator public key",http.StatusBadRequest);return}
		state,err:=a.runtime.Ledger.EconomicStateSnapshot();if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		record,ok:=state.JailedValidators[validator];if !ok{http.Error(w,"jail record not found",http.StatusNotFound);return}
		writeJSON(w,map[string]any{"height":state.Height,"record":record})
	})
	mux.HandleFunc("/validator-set/preview",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		height:=a.runtime.Ledger.Height();if height==^uint64(0){http.Error(w,"chain height exhausted",http.StatusConflict);return};height++
		validators,fingerprint,err:=a.runtime.Ledger.ValidatorSetForTransactions(nil,height);if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		items:=make([]map[string]any,0,len(validators));for _,validator:=range validators{items=append(items,map[string]any{"public_key":hex.EncodeToString(validator.PublicKey),"power":validator.Power})}
		writeJSON(w,map[string]any{"activation_height":height,"fingerprint":fingerprint,"eligible_count":len(items),"validators":items})
	})
	mux.HandleFunc("/governance/proposals",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		limit:=50
		offset:=0
		if raw:=r.URL.Query().Get("limit");raw!=""{parsed,parseErr:=strconv.Atoi(raw);if parseErr!=nil||parsed<1||parsed>100{http.Error(w,"limit must be between 1 and 100",http.StatusBadRequest);return};limit=parsed}
		if raw:=r.URL.Query().Get("offset");raw!=""{parsed,parseErr:=strconv.Atoi(raw);if parseErr!=nil||parsed<0||parsed>MaxGovernanceProposalOffset{http.Error(w,"invalid proposal offset",http.StatusBadRequest);return};offset=parsed}
		state,err:=a.runtime.Ledger.EconomicStateSnapshot()
		if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		proposals:=make([]economics.Proposal,0,len(state.Governance.Proposals))
		for _,proposal:=range state.Governance.Proposals{proposal.Payload=nil;proposals=append(proposals,proposal)}
		sort.Slice(proposals,func(i,j int)bool{return proposals[i].ID<proposals[j].ID})
		total:=len(proposals)
		if offset>total{offset=total}
		end:=offset+limit;if end>total{end=total}
		page:=proposals[offset:end]
		root,err:=state.Governance.Root();if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		writeJSON(w,map[string]any{"height":state.Height,"governance_root":root,"total":total,"offset":offset,"limit":limit,"proposals":page})
	})
	mux.HandleFunc("/governance/proposal",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		id:=r.URL.Query().Get("id")
		raw,err:=hex.DecodeString(id)
		if err!=nil||len(raw)!=32||hex.EncodeToString(raw)!=id{http.Error(w,"proposal ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		state,err:=a.runtime.Ledger.EconomicStateSnapshot()
		if err!=nil{http.Error(w,err.Error(),http.StatusServiceUnavailable);return}
		proposal,ok:=state.Governance.Proposals[id]
		if !ok{http.Error(w,"governance proposal not found",http.StatusNotFound);return}
		votes:=make([]economics.WeightedVote,0,len(state.Governance.Votes[id]))
		for _,vote:=range state.Governance.Votes[id]{votes=append(votes,vote)}
		sort.Slice(votes,func(i,j int)bool{return votes[i].Voter<votes[j].Voter})
		root,err:=state.Governance.Root();if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		writeJSON(w,map[string]any{"height":state.Height,"proposal":proposal,"votes":votes,"governance_root":root})
	})
	mux.HandleFunc("/account-proof",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		address:=r.URL.Query().Get("address")
		raw,err:=hex.DecodeString(address)
		if err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=address {http.Error(w,"address must be a 32-byte lowercase hex public key",http.StatusBadRequest);return}
		proof,err:=a.runtime.Ledger.AccountProof(address)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		writeJSON(w,map[string]any{"state_root":a.runtime.Ledger.StateRoot(),"proof":proof})
	})
	mux.HandleFunc("/account",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		address:=r.URL.Query().Get("address")
		raw,err:=hex.DecodeString(address)
		if err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=address {http.Error(w,"address must be a 32-byte lowercase hex public key",http.StatusBadRequest);return}
		account:=a.runtime.Ledger.Account(address)
		writeJSON(w,map[string]any{"address":address,"account":map[string]uint64{"balance":account.Balance,"nonce":account.Nonce}})
	})
	mux.HandleFunc("/block-headers",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		from,err:=strconv.ParseUint(r.URL.Query().Get("from"),10,64)
		if err!=nil{http.Error(w,"invalid starting block height",http.StatusBadRequest);return}
		to,err:=strconv.ParseUint(r.URL.Query().Get("to"),10,64)
		if err!=nil{http.Error(w,"invalid ending block height",http.StatusBadRequest);return}
		blocks,err:=a.runtime.Ledger.BlocksRange(from,to)
		if err!=nil{http.Error(w,err.Error(),http.StatusBadRequest);return}
		headers:=make([]core.BlockHeader,len(blocks))
		for i,block:=range blocks { headers[i]=block.Header() }
		writeJSON(w,headers)
	})
	mux.HandleFunc("/block-header",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		height,err:=strconv.ParseUint(r.URL.Query().Get("height"),10,64)
		if err!=nil{http.Error(w,"invalid block height",http.StatusBadRequest);return}
		block,err:=a.runtime.Ledger.BlockByHeight(height)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		writeJSON(w,block.Header())
	})
	mux.HandleFunc("/blocks",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		from,err:=strconv.ParseUint(r.URL.Query().Get("from"),10,64)
		if err!=nil{http.Error(w,"invalid starting block height",http.StatusBadRequest);return}
		to,err:=strconv.ParseUint(r.URL.Query().Get("to"),10,64)
		if err!=nil{http.Error(w,"invalid ending block height",http.StatusBadRequest);return}
		blocks,err:=a.runtime.Ledger.BlocksRange(from,to)
		if err!=nil{http.Error(w,err.Error(),http.StatusBadRequest);return}
		writeJSON(w,blocks)
	})
	mux.HandleFunc("/block",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		height,err:=strconv.ParseUint(r.URL.Query().Get("height"),10,64)
		if err!=nil{http.Error(w,"invalid block height",http.StatusBadRequest);return}
		block,err:=a.runtime.Ledger.BlockByHeight(height)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		writeJSON(w,block)
	})
	mux.HandleFunc("/transaction",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		id:=r.URL.Query().Get("id")
		if len(id)!=64 {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		if raw,err:=hex.DecodeString(id);err!=nil || hex.EncodeToString(raw)!=id {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		tx,location,err:=a.runtime.Ledger.TransactionByID(id)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		writeJSON(w,map[string]any{"transaction":tx,"location":location})
	})
	mux.HandleFunc("/transaction-proof",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		id:=r.URL.Query().Get("id")
		if len(id)!=64 {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		if raw,err:=hex.DecodeString(id);err!=nil || hex.EncodeToString(raw)!=id {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		tx,location,err:=a.runtime.Ledger.TransactionByID(id)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		block,err:=a.runtime.Ledger.BlockByHeight(location.Height)
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		proof,err:=block.TransactionProof(tx.ID())
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		writeJSON(w,map[string]any{"header":block.Header(),"proof":proof})
	})
	mux.HandleFunc("/receipt-proof",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		id:=r.URL.Query().Get("id")
		if len(id)!=64 {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		if raw,err:=hex.DecodeString(id);err!=nil || hex.EncodeToString(raw)!=id {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		receipt,err:=a.runtime.Ledger.ReceiptByTxID(id)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		block,err:=a.runtime.Ledger.BlockByHeight(receipt.BlockHeight)
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		proof,err:=block.ReceiptProof(id)
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		writeJSON(w,map[string]any{"header":block.Header(),"receipt":receipt,"proof":proof})
	})
	mux.HandleFunc("/receipt",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		id:=r.URL.Query().Get("id")
		if len(id)!=64 {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		if raw,err:=hex.DecodeString(id);err!=nil || hex.EncodeToString(raw)!=id {http.Error(w,"transaction ID must be 32-byte lowercase hex",http.StatusBadRequest);return}
		receipt,err:=a.runtime.Ledger.ReceiptByTxID(id)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		writeJSON(w,receipt)
	})
	mux.HandleFunc("/block-summary",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		height,err:=strconv.ParseUint(r.URL.Query().Get("height"),10,64)
		if err!=nil{http.Error(w,"invalid block height",http.StatusBadRequest);return}
		summary,err:=a.runtime.Ledger.ExecutionSummary(height)
		if err!=nil{http.Error(w,err.Error(),http.StatusNotFound);return}
		writeJSON(w,summary)
	})
	mux.HandleFunc("/supply",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		summary,err:=a.runtime.Ledger.SupplySummary()
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		writeJSON(w,summary)
	})
	mux.HandleFunc("/fee-quote",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="POST"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		r.Body=http.MaxBytesReader(w,r.Body,1<<20)
		var tx core.Transaction
		dec:=json.NewDecoder(r.Body);dec.DisallowUnknownFields()
		if err:=dec.Decode(&tx);err!=nil{http.Error(w,"invalid transaction JSON: "+err.Error(),http.StatusBadRequest);return}
		if (tx.Version!=core.TransactionVersionChainBound && tx.Version!=core.TransactionVersionEconomic && tx.Version!=core.TransactionVersionGovernance && tx.Version!=core.TransactionVersionEvidence) || tx.ChainID!=a.runtime.Config.ChainID {http.Error(w,core.ErrTransactionChainMismatch.Error(),http.StatusBadRequest);return}
		quote,err:=core.DefaultFeePolicy().Quote(tx,core.EstimateResourceUnits(tx))
		if err!=nil{http.Error(w,err.Error(),http.StatusBadRequest);return}
		writeJSON(w,quote)
	})
	mux.HandleFunc("/fees",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		writeJSON(w,core.DefaultFeePolicy())
	})
	mux.HandleFunc("/peers",func(w http.ResponseWriter,r *http.Request){if r.Method!="GET"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return};writeJSON(w,a.runtime.Node.PeerStatuses())})
	mux.HandleFunc("/tx",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="POST"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		r.Body=http.MaxBytesReader(w,r.Body,1<<20)
		var tx core.Transaction
		dec:=json.NewDecoder(r.Body);dec.DisallowUnknownFields()
		if err:=dec.Decode(&tx);err!=nil{http.Error(w,"invalid transaction JSON: "+err.Error(),http.StatusBadRequest);return}
		if err:=tx.Verify();err!=nil{http.Error(w,err.Error(),http.StatusBadRequest);return}
		if err:=a.runtime.Service.BroadcastTransaction(tx);err!=nil{http.Error(w,err.Error(),http.StatusConflict);return}
		writeJSON(w,map[string]string{"transaction_id":tx.ID(),"status":"accepted_to_mempool"})
	})
	mux.HandleFunc("/sync",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="POST"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		if err:=a.runtime.Service.SyncWithPeers();err!=nil{http.Error(w,err.Error(),http.StatusConflict);return}
		writeJSON(w,map[string]string{"status":"sync_requested"})
	})
	mux.HandleFunc("/propose",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="POST"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		if !a.runtime.Config.ValidatorEnabled{http.Error(w,"validator mode is disabled",http.StatusForbidden);return}
		block,err:=a.runtime.ProposePendingBlock()
		if err!=nil{http.Error(w,err.Error(),http.StatusConflict);return}
		writeJSON(w,map[string]any{"height":block.Height,"hash":block.Hash,"transactions":len(block.Transactions),"status":"proposal_broadcast"})
	})
	mux.HandleFunc("/produce",func(w http.ResponseWriter,r *http.Request){
		if r.Method!="POST"{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
		if !a.runtime.Config.DevMode{http.Error(w,"manual block production is disabled",http.StatusForbidden);return}
		selected,err:=a.runtime.Pool.SelectCandidates(a.runtime.Ledger.Account,core.DefaultFeePolicy(),mempool.SelectionLimits{MaxTransactions:100,MaxResourceUnits:100000,MaxBytes:1<<20})
		if err!=nil{http.Error(w,err.Error(),http.StatusInternalServerError);return}
		if len(selected.Transactions)==0{http.Error(w,"no eligible transactions in mempool",http.StatusConflict);return}
		producer:=core.BlockProducer{Ledger:a.runtime.Ledger,ChainID:a.runtime.Config.ChainID,ProducerPublicKey:a.runtime.ProducerPublicKey,FeePolicy:core.DefaultFeePolicy(),Limits:core.BlockProductionLimits{MaxTransactions:100,MaxResourceUnits:100000,MaxEncodedBytes:1<<20}}
		block,err:=producer.Produce(selected.Transactions,time.Now().Unix());if err!=nil{http.Error(w,err.Error(),http.StatusConflict);return}
		if err=a.runtime.Ledger.ApplyBlock(block);err!=nil{http.Error(w,err.Error(),http.StatusConflict);return}
		if err=a.runtime.Pool.RemoveIncluded(block);err!=nil{http.Error(w,fmt.Sprintf("block committed but mempool cleanup failed: %v",err),http.StatusInternalServerError);return}
		broadcastErr:=a.runtime.Service.BroadcastBlock(block)
		writeJSON(w,map[string]any{"height":block.Height,"hash":block.Hash,"transactions":len(block.Transactions),"broadcast_error":errorString(broadcastErr)})
	})
	return mux
}

func (a *APIServer) Start(address string) error {
	host,_,splitErr:=net.SplitHostPort(address)
	if splitErr!=nil{return splitErr}
	if host!="localhost" {ip:=net.ParseIP(host);if ip==nil || !ip.IsLoopback(){return errors.New("HTTP API must bind to localhost or a loopback IP; remote API authentication is not implemented")}}
	listener,err:=net.Listen("tcp",address);if err!=nil{return err}
	a.listener=listener
	a.server=&http.Server{Handler:a.handler(),ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:10*time.Second,IdleTimeout:30*time.Second}
	go func(){_ = a.server.Serve(listener)}()
	return nil
}

func (a *APIServer) Close(ctx context.Context) error {
	if a.server==nil{return nil}
	err:=a.server.Shutdown(ctx)
	if errors.Is(err,http.ErrServerClosed){return nil}
	return err
}

func writeJSON(w http.ResponseWriter,value any){w.Header().Set("Content-Type","application/json");_ = json.NewEncoder(w).Encode(value)}
func errorString(err error)string{if err==nil{return ""};return err.Error()}

// Addr reports the actual HTTP listener address, including an ephemeral port.
func (a *APIServer) Addr() string { if a.listener==nil{return ""}; return a.listener.Addr().String() }

func activeJailCount(records map[string]economics.JailRecord)int{
	count:=0;for _,record:=range records{if record.UnjailedAtHeight==0{count++}};return count
}
