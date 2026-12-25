package core

import (
	"encoding/hex"
	"errors"
	"math"
)

var ErrInvalidHeaderChain = errors.New("invalid block header chain")

// VerifyHeaderChain verifies sequential header hashes and parent links starting
// from an independently trusted height/hash anchor. It does not prove consensus
// finality or validator signatures.
func VerifyHeaderChain(headers []BlockHeader, trustedHeight uint64, trustedHash string) error {
	anchor,err:=hex.DecodeString(trustedHash)
	if err!=nil || len(anchor)!=32 || hex.EncodeToString(anchor)!=trustedHash { return ErrInvalidHeaderChain }
	if len(headers)==0 || trustedHeight==math.MaxUint64 { return ErrInvalidHeaderChain }
	previousHeight:=trustedHeight
	previousHash:=trustedHash
	var previousTimestamp int64
	for i,header:=range headers {
		if previousHeight==math.MaxUint64 || header.Height!=previousHeight+1 || header.PreviousHash!=previousHash || !header.VerifyHash() {
			return ErrInvalidHeaderChain
		}
		if i>0 && header.Timestamp<previousTimestamp { return ErrInvalidHeaderChain }
		if header.BaseFeePerUnit!=DefaultFeePolicy().BaseFeePerUnit { return ErrInvalidHeaderChain }
		previousHeight=header.Height
		previousHash=header.Hash
		previousTimestamp=header.Timestamp
	}
	return nil
}
