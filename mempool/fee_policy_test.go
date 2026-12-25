package mempool

import (
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func TestFeePolicyRejectsLegacyAndAcceptsAdequateFee(t *testing.T) {
	_,private,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	policy:=core.FeePolicy{BaseFeePerUnit:2,MaxFeePerUnit:20,MaxTipPerUnit:5,RequireFeeAware:true}
	pool,err:=New(4,RequireFeePolicy(policy));if err!=nil{t.Fatal(err)}
	legacy:=core.Transaction{Recipient:recipient,Amount:1,Nonce:1}
	if err:=legacy.Sign(private);err!=nil{t.Fatal(err)}
	if err:=pool.Add(legacy);!errors.Is(err,ErrRejected){t.Fatalf("legacy transaction should be rejected: %v",err)}
	feeAware:=core.Transaction{Recipient:recipient,Amount:1,Nonce:1}
	if err:=feeAware.SignFeeAware(private,4,1);err!=nil{t.Fatal(err)}
	if err:=pool.Add(feeAware);err!=nil{t.Fatalf("valid fee-aware transaction rejected: %v",err)}
}
