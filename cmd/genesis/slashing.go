package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
)

type consensusVoteEvidenceJSON struct {
	ChainID string
	Height uint64
	Round uint64
	Step uint8
	BlockHash string
	ValidatorPublicKey []byte
	Signature []byte
}

type consensusValidatorJSON struct { PublicKey []byte; Power uint64 }

type consensusEquivocationEvidenceJSON struct {
	First consensusVoteEvidenceJSON `json:"first"`
	Second consensusVoteEvidenceJSON `json:"second"`
	ValidatorSet []consensusValidatorJSON `json:"validator_set"`
	ValidatorSetFingerprint string `json:"validator_set_fingerprint"`
}

func decodeDoubleSignEvidence(data []byte)(economics.DoubleSignEvidence,error){
	decodeStrict:=func(target any)error{
		decoder:=json.NewDecoder(bytes.NewReader(data));decoder.DisallowUnknownFields()
		if err:=decoder.Decode(target);err!=nil{return err}
		if err:=decoder.Decode(new(any));err!=io.EOF{return errors.New("evidence file contains trailing data")}
		return nil
	}
	var evidence economics.DoubleSignEvidence
	if err:=decodeStrict(&evidence);err==nil{return evidence,nil}
	var wire consensusEquivocationEvidenceJSON
	if err:=decodeStrict(&wire);err!=nil{return economics.DoubleSignEvidence{},fmt.Errorf("invalid evidence JSON: %w",err)}
	convert:=func(v consensusVoteEvidenceJSON)economics.SignedVoteEvidence{
		return economics.SignedVoteEvidence{ChainID:v.ChainID,Height:v.Height,Round:v.Round,Step:v.Step,BlockHash:v.BlockHash,ValidatorPublicKey:append([]byte(nil),v.ValidatorPublicKey...),Signature:append([]byte(nil),v.Signature...)}
	}
	entries:=make([]economics.ValidatorSetEntry,len(wire.ValidatorSet));for i,v:=range wire.ValidatorSet{entries[i]=economics.ValidatorSetEntry{PublicKey:append([]byte(nil),v.PublicKey...),Power:v.Power}}
	return economics.DoubleSignEvidence{First:convert(wire.First),Second:convert(wire.Second),ValidatorSet:entries,ValidatorSetFingerprint:wire.ValidatorSetFingerprint},nil
}

func reportDoubleSign(args []string)error{
	fs:=flag.NewFlagSet("report-double-sign",flag.ContinueOnError)
	keyPath:=fs.String("key-file","wallet.key","encrypted reporter wallet file")
	passwordEnv:=fs.String("password-env","GENESIS_WALLET_PASSWORD","environment variable containing wallet password")
	evidencePath:=fs.String("evidence-file","","JSON file containing two signed conflicting votes")
	nonce:=fs.Uint64("nonce",0,"next reporter account nonce; zero reads node state")
	chainID:=fs.String("chain-id","","chain identifier; empty reads node status")
	feeCap:=fs.Uint64("fee-cap",1000,"maximum fee per resource unit")
	tip:=fs.Uint64("tip",0,"priority tip per resource unit")
	api:=fs.String("api","http://127.0.0.1:8545","node HTTP API base URL")
	if err:=fs.Parse(args);err!=nil{return err}
	if *evidencePath==""{return errors.New("--evidence-file is required")}
	evidenceBytes,err:=os.ReadFile(*evidencePath);if err!=nil{return err}
	if len(evidenceBytes)==0||len(evidenceBytes)>65536{return errors.New("evidence file must contain 1–65536 bytes")}
	evidence,err:=decodeDoubleSignEvidence(evidenceBytes);if err!=nil{return err}
	keyText,err:=os.ReadFile(*keyPath);if err!=nil{return err}
	password,err:=passwordFromEnv(*passwordEnv);if err!=nil{return err}
	privateKey,err:=decryptWallet(keyText,password);if err!=nil{return err};defer wipeBytes(privateKey)
	baseURL:=strings.TrimRight(*api,"/")
	if *chainID==""{var status struct{ChainID string `json:"chain_id"`};if err=apiJSON(baseURL+"/status",http.MethodGet,nil,&status);err!=nil{return err};*chainID=status.ChainID}
	if *chainID==""{return errors.New("node returned an empty chain ID")}
	publicKey:=privateKey.Public().(ed25519.PublicKey)
	var account struct{Account struct{Balance uint64 `json:"balance"`;Nonce uint64 `json:"nonce"`} `json:"account"`}
	if err=apiJSON(baseURL+"/account?address="+hex.EncodeToString(publicKey),http.MethodGet,nil,&account);err!=nil{return err}
	if account.Account.Nonce==^uint64(0){return errors.New("reporter account nonce is exhausted")}
	expected:=account.Account.Nonce+1
	if *nonce==0{*nonce=expected}else if *nonce!=expected{return fmt.Errorf("provided nonce %d is stale or out of order; node expects %d",*nonce,expected)}
	tx:=core.Transaction{Nonce:*nonce}
	if err=tx.SignDoubleSignReportForChain(privateKey,*chainID,evidence,*feeCap,*tip);err!=nil{return err}
	body,err:=json.Marshal(tx);if err!=nil{return err}
	var quote core.FeeQuote
	if err=apiJSON(baseURL+"/fee-quote",http.MethodPost,body,&quote);err!=nil{return err}
	if account.Account.Balance<quote.EstimatedFee{return fmt.Errorf("insufficient liquid balance for evidence report fee: requires %d, account has %d",quote.EstimatedFee,account.Account.Balance)}
	fmt.Printf("Chain: %s\nOffending validator: %s\nOffence height: %d\nEstimated fee: %d\nTransaction ID: %s\n",*chainID,hex.EncodeToString(evidence.First.ValidatorPublicKey),evidence.First.Height,quote.EstimatedFee,tx.ID())
	return requestJSON(baseURL+"/tx",http.MethodPost,body,os.Stdout)
}
