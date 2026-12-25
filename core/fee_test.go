package core

import (
	"crypto/ed25519"
	"errors"
	"math"
	"testing"
)

func signedFeeTx(t *testing.T, private ed25519.PrivateKey, recipient ed25519.PublicKey, cap, tip uint64) Transaction {
	t.Helper()
	tx:=Transaction{Recipient:recipient,Amount:10,Nonce:1}
	if err:=tx.SignFeeAware(private,cap,tip);err!=nil{t.Fatal(err)}
	return tx
}

func TestFeeQuoteAndLimits(t *testing.T) {
	_,private,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	tx:=signedFeeTx(t,private,recipient,8,2)
	policy:=FeePolicy{BaseFeePerUnit:3,MaxFeePerUnit:10,MaxTipPerUnit:3,MaxTotalFee:10000,RequireFeeAware:true}
	units:=EstimateResourceUnits(tx)
	quote,err:=policy.Quote(tx,units);if err!=nil{t.Fatal(err)}
	if quote.EffectiveFeePerUnit!=5 || quote.MaximumFee!=8*units || quote.EstimatedFee!=5*units || quote.PriorityFee!=2*units {t.Fatalf("unexpected quote: %+v",quote)}
	if err:=policy.Validate(tx);err!=nil{t.Fatal(err)}
	if _,err:=(FeePolicy{BaseFeePerUnit:1}).Quote(legacyTransactionForFeeTest(t,private,recipient),units);!errors.Is(err,ErrFeeAwareRequired){t.Fatalf("legacy transaction bypassed nonzero base fee: %v",err)}
	tooLow:=signedFeeTx(t,private,recipient,2,1)
	if _,err:=policy.Quote(tooLow,units);!errors.Is(err,ErrFeeBelowBase){t.Fatalf("expected base fee rejection, got %v",err)}
	tooHigh:=signedFeeTx(t,private,recipient,8,4)
	if _,err:=policy.Quote(tooHigh,units);!errors.Is(err,ErrFeeLimitExceeded){t.Fatalf("expected tip limit rejection, got %v",err)}
	legacy:=Transaction{Recipient:recipient,Amount:1,Nonce:1}; if err:=legacy.Sign(private);err!=nil{t.Fatal(err)}
	if _,err:=policy.Quote(legacy,units);!errors.Is(err,ErrFeeAwareRequired){t.Fatalf("expected fee-aware requirement, got %v",err)}
}

func TestFeeQuoteOverflowAndZeroBase(t *testing.T) {
	_,private,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	tx:=signedFeeTx(t,private,recipient,math.MaxUint64,0)
	if _,err:=(FeePolicy{}).Quote(tx,2);!errors.Is(err,ErrFeeOverflow){t.Fatalf("expected overflow, got %v",err)}
	zero:=signedFeeTx(t,private,recipient,0,0)
	quote,err:=(FeePolicy{RequireFeeAware:true}).Quote(zero,EstimateResourceUnits(zero))
	if err!=nil || quote.EstimatedFee!=0 {t.Fatalf("zero-base transition quote failed: %+v %v",quote,err)}
}

func TestLegacyTransactionSigningEncodingRemainsSupported(t *testing.T) {
	_,private,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:1,Nonce:1}
	if err:=tx.Sign(private);err!=nil{t.Fatal(err)}
	if tx.Version!=TransactionVersionLegacy || tx.Verify()!=nil {t.Fatal("legacy signing path changed")}
	feeTx:=Transaction{Recipient:recipient,Amount:1,Nonce:1}
	if err:=feeTx.SignFeeAware(private,5,1);err!=nil{t.Fatal(err)}
	if feeTx.ID()==tx.ID(){t.Fatal("legacy and fee-aware transaction IDs unexpectedly match")}
}

func legacyTransactionForFeeTest(t *testing.T, private ed25519.PrivateKey, recipient ed25519.PublicKey) Transaction {
	t.Helper()
	tx:=Transaction{Recipient:recipient,Amount:1,Nonce:99}
	if err:=tx.Sign(private);err!=nil{t.Fatal(err)}
	return tx
}
