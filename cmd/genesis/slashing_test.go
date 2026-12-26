package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
)

func cliDoubleSignEvidence(t *testing.T,chain string)economics.DoubleSignEvidence{
	t.Helper()
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	makeVote:=func(hash string)consensus.Vote{
		vote:=consensus.Vote{ChainID:chain,Height:4,Round:1,Step:consensus.Precommit,BlockHash:hash}
		if err:=consensus.SignVote(&vote,private);err!=nil{t.Fatal(err)}
		return vote
	}
	a:=makeVote("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	b:=makeVote("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	entries:=[]economics.ValidatorSetEntry{{PublicKey:append([]byte(nil),pub...),Power:1}}
	fingerprint,err:=economics.CalculateValidatorSetFingerprint(entries);if err!=nil{t.Fatal(err)}
	return economics.DoubleSignEvidence{
		First:economics.SignedVoteEvidence{ChainID:a.ChainID,Height:a.Height,Round:a.Round,Step:uint8(a.Step),BlockHash:a.BlockHash,ValidatorPublicKey:pub,Signature:a.Signature},
		Second:economics.SignedVoteEvidence{ChainID:b.ChainID,Height:b.Height,Round:b.Round,Step:uint8(b.Step),BlockHash:b.BlockHash,ValidatorPublicKey:pub,Signature:b.Signature},
		ValidatorSet:entries,ValidatorSetFingerprint:fingerprint,
	}
}

func TestReportDoubleSignCLIUsesEncryptedWalletAndSubmitsVerifiedEvidence(t *testing.T){
	reporterPub,reporterPrivate,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	password:="test-wallet-password-2026"
	walletBytes,_,err:=encryptWallet(reporterPrivate,password);if err!=nil{t.Fatal(err)}
	dir:=t.TempDir();walletPath:=filepath.Join(dir,"wallet.key");if err=os.WriteFile(walletPath,walletBytes,0600);err!=nil{t.Fatal(err)}
	evidence:=cliDoubleSignEvidence(t,"cli-slashing-test")
	wire:=consensus.EquivocationEvidence{
		First:consensus.Vote{ChainID:evidence.First.ChainID,Height:evidence.First.Height,Round:evidence.First.Round,Step:consensus.Step(evidence.First.Step),BlockHash:evidence.First.BlockHash,ValidatorPublicKey:evidence.First.ValidatorPublicKey,Signature:evidence.First.Signature},
		Second:consensus.Vote{ChainID:evidence.Second.ChainID,Height:evidence.Second.Height,Round:evidence.Second.Round,Step:consensus.Step(evidence.Second.Step),BlockHash:evidence.Second.BlockHash,ValidatorPublicKey:evidence.Second.ValidatorPublicKey,Signature:evidence.Second.Signature},
		ValidatorSet:[]consensus.Validator{{PublicKey:evidence.ValidatorSet[0].PublicKey,Power:evidence.ValidatorSet[0].Power}},ValidatorSetFingerprint:evidence.ValidatorSetFingerprint,
	}
	evidenceBytes,err:=json.Marshal(wire);if err!=nil{t.Fatal(err)}
	evidencePath:=filepath.Join(dir,"evidence.json");if err=os.WriteFile(evidencePath,evidenceBytes,0600);err!=nil{t.Fatal(err)}
	t.Setenv("GENESIS_WALLET_PASSWORD",password)
	var submitted core.Transaction
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path{
		case "/status": _=json.NewEncoder(w).Encode(map[string]string{"chain_id":"cli-slashing-test"})
		case "/account": _=json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":10000,"nonce":0}})
		case "/fee-quote":
			var tx core.Transaction;if err:=json.NewDecoder(r.Body).Decode(&tx);err!=nil{t.Error(err);return}
			if tx.Version!=core.TransactionVersionEvidence||tx.Action!=core.ActionReportDoubleSign{t.Errorf("unexpected evidence transaction: %+v",tx)}
			_=json.NewEncoder(w).Encode(core.FeeQuote{EstimatedFee:80})
		case "/tx":
			if err:=json.NewDecoder(r.Body).Decode(&submitted);err!=nil{t.Error(err);return}
			_=json.NewEncoder(w).Encode(map[string]string{"status":"accepted_to_mempool"})
		default: http.NotFound(w,r)
		}
	}))
	defer server.Close()
	if err:=reportDoubleSign([]string{"--key-file",walletPath,"--evidence-file",evidencePath,"--api",server.URL});err!=nil{t.Fatal(err)}
	if err:=submitted.Verify();err!=nil{t.Fatal(err)}
	if submitted.Action!=core.ActionReportDoubleSign||submitted.Version!=core.TransactionVersionEvidence||submitted.Nonce!=1||string(submitted.Sender)!=string(reporterPub){t.Fatalf("unexpected submitted transaction: %+v",submitted)}
}

func TestReportDoubleSignCLIDoesNotSubmitTamperedEvidence(t *testing.T){
	_,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	password:="test-wallet-password-2026"
	walletBytes,_,err:=encryptWallet(private,password);if err!=nil{t.Fatal(err)}
	dir:=t.TempDir();walletPath:=filepath.Join(dir,"wallet.key");if err=os.WriteFile(walletPath,walletBytes,0600);err!=nil{t.Fatal(err)}
	evidence:=cliDoubleSignEvidence(t,"cli-slashing-test")
	evidence.Second.BlockHash="cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	evidenceBytes,err:=json.Marshal(evidence);if err!=nil{t.Fatal(err)}
	evidencePath:=filepath.Join(dir,"evidence.json");if err=os.WriteFile(evidencePath,evidenceBytes,0600);err!=nil{t.Fatal(err)}
	t.Setenv("GENESIS_WALLET_PASSWORD",password)
	submitted:=false
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){if r.URL.Path=="/status"{_=json.NewEncoder(w).Encode(map[string]string{"chain_id":"cli-slashing-test"});return};if r.URL.Path=="/account"{_=json.NewEncoder(w).Encode(map[string]any{"account":map[string]uint64{"balance":10000,"nonce":0}});return};if r.URL.Path=="/tx"{submitted=true}}))
	defer server.Close()
	if err:=reportDoubleSign([]string{"--key-file",walletPath,"--evidence-file",evidencePath,"--api",server.URL});err==nil{t.Fatal("tampered evidence was accepted")}
	if submitted{t.Fatal("tampered evidence reached node submission endpoint")}
}
