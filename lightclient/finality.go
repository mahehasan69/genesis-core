// Package lightclient verifies block-header continuity together with validator
// commit certificates. It intentionally requires a trusted validator set.
package lightclient

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

var ErrInvalidFinalizedChain = errors.New("invalid finalized header chain")

type FinalizedHeader struct {
	Header core.BlockHeader `json:"header"`
	Certificate consensus.CommitCertificate `json:"certificate"`
}

// VerifyFinalizedHeaderChain checks structural header continuity from a trusted
// anchor and verifies a strict weighted precommit quorum for every header.
// The same validator set is used throughout; validator-set transitions are
// deliberately not inferred or accepted by this version.
func VerifyFinalizedHeaderChain(entries []FinalizedHeader,trustedHeight uint64,trustedHash,chainID string,set *consensus.ValidatorSet)error{
	if len(entries)==0 || chainID=="" || set==nil{return ErrInvalidFinalizedChain}
	headers:=make([]core.BlockHeader,len(entries))
	for i,entry:=range entries{
		header:=entry.Header
		cert:=entry.Certificate
		if !header.VerifyHash() || cert.ChainID!=chainID || cert.Height!=header.Height || cert.BlockHash!=header.Hash {
			return fmt.Errorf("%w: certificate/header mismatch at height %d",ErrInvalidFinalizedChain,header.Height)
		}
		if err:=cert.Verify(set);err!=nil{return fmt.Errorf("%w: certificate at height %d: %v",ErrInvalidFinalizedChain,header.Height,err)}
		headers[i]=header
	}
	if err:=core.VerifyHeaderChain(headers,trustedHeight,trustedHash);err!=nil{return fmt.Errorf("%w: %v",ErrInvalidFinalizedChain,err)}
	return nil
}

// Digest commits to the ordered header hashes and their canonical certificate
// digests. It is an identifier, not a substitute for VerifyFinalizedHeaderChain.
func Digest(entries []FinalizedHeader)(string,error){
	if len(entries)==0{return "",ErrInvalidFinalizedChain}
	data:=append([]byte("GENESIS-FINALIZED-HEADER-CHAIN-v1"),0)
	for _,entry:=range entries{
		certDigest,err:=entry.Certificate.Digest();if err!=nil{return "",err}
		data=append(data,[]byte(entry.Header.Hash)...)
		data=append(data,0)
		data=append(data,[]byte(certDigest)...)
		data=append(data,0)
	}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}
