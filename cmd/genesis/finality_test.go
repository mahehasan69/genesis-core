package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/lightclient"
)

func writeFinalityJSON(t *testing.T,path string,value any){
	t.Helper();data,err:=json.Marshal(value);if err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
}

func finalityCLIFixture(t *testing.T)(string,string,string,string,[]lightclient.FinalizedHeader,[]validatorFileEntry){
	t.Helper()
	ledger:=core.NewLedger(nil);genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4);validatorEntries:=make([]validatorFileEntry,4)
	for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1};validatorEntries[i]=validatorFileEntry{PublicKey:hex.EncodeToString(pub),Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.Hash=block.CalculateHash()
	votes:=make([]consensus.Vote,3)
	for i:=range votes{votes[i]=consensus.Vote{ChainID:"cli-finality-test",Height:1,Round:0,Step:consensus.Precommit,BlockHash:block.Hash};if err:=consensus.SignVote(&votes[i],keys[i]);err!=nil{t.Fatal(err)}}
	cert,err:=consensus.BuildCommitCertificate(votes,set,"cli-finality-test",1,0,block.Hash);if err!=nil{t.Fatal(err)}
	entries:=[]lightclient.FinalizedHeader{{Header:block.Header(),Certificate:cert}}
	return genesis.Hash,"cli-finality-test",set.Fingerprint(),block.Hash,entries,validatorEntries
}

func TestVerifyFinalityCommandAcceptsValidTrustedFinalizedRange(t *testing.T){
	anchor,chainID,validatorFingerprint,_,entries,validators:=finalityCLIFixture(t)
	dir:=t.TempDir();headersPath:=filepath.Join(dir,"headers.json");validatorsPath:=filepath.Join(dir,"validators.json")
	writeFinalityJSON(t,headersPath,entries);writeFinalityJSON(t,validatorsPath,validators)
	args:=[]string{"--headers",headersPath,"--validators",validatorsPath,"--chain-id",chainID,"--trusted-height=0","--trusted-hash",anchor}
	if err:=verifyFinalityCommand(args);err!=nil{t.Fatalf("valid finalized range rejected: %v",err)}
	pinned:=append([]string(nil),args...);pinned=append(pinned,"--validator-fingerprint",validatorFingerprint)
	if err:=verifyFinalityCommand(pinned);err!=nil{t.Fatalf("valid pinned validator fingerprint rejected: %v",err)}
	wrongPin:=append([]string(nil),args...);wrongPin=append(wrongPin,"--validator-fingerprint",strings.Repeat("0",64))
	if err:=verifyFinalityCommand(wrongPin);err==nil{t.Fatal("wrong trusted validator fingerprint accepted")}
}

func TestVerifyFinalityCommandRejectsTamperingAndWrongAnchor(t *testing.T){
	anchor,chainID,_,_,entries,validators:=finalityCLIFixture(t)
	dir:=t.TempDir();headersPath:=filepath.Join(dir,"headers.json");validatorsPath:=filepath.Join(dir,"validators.json")
	writeFinalityJSON(t,validatorsPath,validators)
	args:=[]string{"--headers",headersPath,"--validators",validatorsPath,"--chain-id",chainID,"--trusted-height=0","--trusted-hash",anchor}
	changed:=entries[0];changed.Certificate.Votes=append([]consensus.Vote(nil),entries[0].Certificate.Votes...)
	changed.Certificate.Votes[0].Signature=append([]byte(nil),changed.Certificate.Votes[0].Signature...)
	changed.Certificate.Votes[0].Signature[0]^=0xff
	writeFinalityJSON(t,headersPath,[]lightclient.FinalizedHeader{changed})
	if err:=verifyFinalityCommand(args);err==nil{t.Fatal("tampered finality signature accepted")}
	writeFinalityJSON(t,headersPath,entries)
	wrongAnchor:=append([]string(nil),args...);wrongAnchor[len(wrongAnchor)-1]=strings.Repeat("0",64)
	if err:=verifyFinalityCommand(wrongAnchor);err==nil{t.Fatal("wrong trusted anchor accepted")}
}

func TestVerifyFinalityCommandRejectsMalformedValidatorFiles(t *testing.T){
	anchor,chainID,_,_,entries,_:=finalityCLIFixture(t)
	dir:=t.TempDir();headersPath:=filepath.Join(dir,"headers.json");validatorsPath:=filepath.Join(dir,"validators.json")
	writeFinalityJSON(t,headersPath,entries)
	if err:=os.WriteFile(validatorsPath,[]byte(`[{"public_key":"bad","power":1}]`),0600);err!=nil{t.Fatal(err)}
	args:=[]string{"--headers",headersPath,"--validators",validatorsPath,"--chain-id",chainID,"--trusted-height=0","--trusted-hash",anchor}
	if err:=verifyFinalityCommand(args);err==nil{t.Fatal("malformed validator public key accepted")}
	if err:=os.WriteFile(validatorsPath,[]byte(`[{"public_key":"`+strings.Repeat("0",64)+`","power":1,"unexpected":true}]`),0600);err!=nil{t.Fatal(err)}
	if err:=verifyFinalityCommand(args);err==nil{t.Fatal("unknown validator JSON field accepted")}
}
