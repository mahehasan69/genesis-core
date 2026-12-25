package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/lightclient"
)

type validatorFileEntry struct {
	PublicKey string `json:"public_key"`
	Power uint64 `json:"power"`
}

func readStrictJSONFile(path string,maxBytes int64,dst any)error{
	if path==""{return errors.New("file path is required")}
	info,err:=os.Stat(path);if err!=nil{return err}
	if info.Size()<=0 || info.Size()>maxBytes{return errors.New("JSON file size is outside the allowed limit")}
	data,err:=os.ReadFile(path);if err!=nil{return err}
	dec:=json.NewDecoder(bytes.NewReader(data));dec.DisallowUnknownFields()
	if err:=dec.Decode(dst);err!=nil{return err}
	if err:=dec.Decode(new(any));err!=io.EOF{return errors.New("JSON file contains trailing data")}
	return nil
}

// verifyFinalityCommand independently verifies a JSON finalized-header range
// against an explicitly supplied trusted validator set and anchor.
func verifyFinalityCommand(args []string)error{
	fs:=flag.NewFlagSet("verify-finality",flag.ContinueOnError)
	headersPath:=fs.String("headers","","JSON file containing finalized headers and certificates")
	validatorsPath:=fs.String("validators","","JSON file containing validator public keys and voting powers")
	chainID:=fs.String("chain-id","","expected chain identifier")
	trustedHeight:=fs.Uint64("trusted-height",0,"trusted anchor height")
	trustedHash:=fs.String("trusted-hash","","trusted anchor block hash")
	expectedValidatorFingerprint:=fs.String("validator-fingerprint","","optional independently trusted validator-set fingerprint")
	if err:=fs.Parse(args);err!=nil{return err}
	if *chainID==""{return errors.New("--chain-id is required")}
	if err:=validateHashHex(*trustedHash);err!=nil{return fmt.Errorf("--trusted-hash %w",err)}
	var validatorsJSON []validatorFileEntry
	if err:=readStrictJSONFile(*validatorsPath,1<<20,&validatorsJSON);err!=nil{return fmt.Errorf("read validators: %w",err)}
	if len(validatorsJSON)==0 || len(validatorsJSON)>4096{return errors.New("validator set must contain 1 to 4096 entries")}
	validators:=make([]consensus.Validator,len(validatorsJSON))
	for i,item:=range validatorsJSON{
		raw,err:=hex.DecodeString(item.PublicKey)
		if err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=item.PublicKey || item.Power==0{return fmt.Errorf("invalid validator entry %d",i)}
		validators[i]=consensus.Validator{PublicKey:raw,Power:item.Power}
	}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{return fmt.Errorf("validator set: %w",err)}
	if *expectedValidatorFingerprint!="" { if err:=validateHashHex(*expectedValidatorFingerprint);err!=nil{return fmt.Errorf("--validator-fingerprint %w",err)};if set.Fingerprint()!=*expectedValidatorFingerprint{return errors.New("validator set does not match trusted fingerprint")} }
	var entries []lightclient.FinalizedHeader
	if err:=readStrictJSONFile(*headersPath,64<<20,&entries);err!=nil{return fmt.Errorf("read finalized headers: %w",err)}
	if len(entries)==0 || len(entries)>10000{return errors.New("finalized header range must contain 1 to 10000 entries")}
	if err:=lightclient.VerifyFinalizedHeaderChain(entries,*trustedHeight,*trustedHash,*chainID,set);err!=nil{return err}
	digest,err:=lightclient.Digest(entries);if err!=nil{return err}
	result:=struct{
		Verified bool `json:"verified"`
		ChainID string `json:"chain_id"`
		HeaderCount int `json:"header_count"`
		FirstHeight uint64 `json:"first_height"`
		FinalHeight uint64 `json:"final_height"`
		FinalHash string `json:"final_hash"`
		ValidatorSetFingerprint string `json:"validator_set_fingerprint"`
		FinalityDigest string `json:"finality_digest"`
	}{true,*chainID,len(entries),entries[0].Header.Height,entries[len(entries)-1].Header.Height,entries[len(entries)-1].Header.Hash,set.Fingerprint(),digest}
	enc:=json.NewEncoder(os.Stdout);enc.SetIndent("","  ")
	return enc.Encode(result)
}

