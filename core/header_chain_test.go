package core

import (
	"errors"
	"testing"
)

func TestVerifyHeaderChainFromTrustedGenesisAnchor(t *testing.T) {
	genesis:=NewBlock(0,"",nil)
	genesis.GenesisStateRoot="trusted-state-root"
	genesis.Hash=genesis.CalculateHash()
	first:=NewBlock(1,genesis.Hash,nil)
	first.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit
	first.Hash=first.CalculateHash()
	second:=NewBlock(2,first.Hash,nil)
	second.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit
	if second.Timestamp<first.Timestamp { second.Timestamp=first.Timestamp }
	second.Hash=second.CalculateHash()
	headers:=[]BlockHeader{first.Header(),second.Header()}
	if err:=VerifyHeaderChain(headers,0,genesis.Hash);err!=nil { t.Fatalf("valid header chain rejected: %v",err) }
	broken:=append([]BlockHeader(nil),headers...)
	broken[1].PreviousHash=genesis.Hash
	if !errors.Is(VerifyHeaderChain(broken,0,genesis.Hash),ErrInvalidHeaderChain) { t.Fatal("broken parent link was accepted") }
	broken=append([]BlockHeader(nil),headers...)
	broken[1].Timestamp=broken[0].Timestamp-1
	broken[1].Hash=broken[1].CalculateHash()
	if !errors.Is(VerifyHeaderChain(broken,0,genesis.Hash),ErrInvalidHeaderChain) { t.Fatal("timestamp regression was accepted") }
	if !errors.Is(VerifyHeaderChain(headers,0,"bad"),ErrInvalidHeaderChain) { t.Fatal("malformed trusted anchor was accepted") }
}

func TestVerifyHeaderChainRejectsWrongBaseFeeAndHeaderHash(t *testing.T) {
	genesis:=NewBlock(0,"",nil)
	genesis.GenesisStateRoot="root"
	genesis.Hash=genesis.CalculateHash()
	block:=NewBlock(1,genesis.Hash,nil)
	block.BaseFeePerUnit=DefaultFeePolicy().BaseFeePerUnit
	block.Hash=block.CalculateHash()
	header:=block.Header()
	header.BaseFeePerUnit++
	header.Hash=header.CalculateHash()
	if !errors.Is(VerifyHeaderChain([]BlockHeader{header},0,genesis.Hash),ErrInvalidHeaderChain) { t.Fatal("header with non-protocol base fee was accepted") }
	header=block.Header()
	header.Hash="00"
	if !errors.Is(VerifyHeaderChain([]BlockHeader{header},0,genesis.Hash),ErrInvalidHeaderChain) { t.Fatal("header with invalid hash was accepted") }
}
