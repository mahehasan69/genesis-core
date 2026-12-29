package core

import (
	"crypto/ed25519"
	"path/filepath"
	"testing"
)

func TestBlockProducerBuildsAndAppliesCandidate(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),map[string]uint64{AccountID(pub):100})
	if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:25,Nonce:1}
	if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,Limits:BlockProductionLimits{MaxTransactions:2,MaxResourceUnits:1000,MaxEncodedBytes:4096}}
	block,err:=producer.Produce([]Transaction{tx},1);if err!=nil{t.Fatal(err)}
	if block.Height!=1||block.PreviousHash!=ledger.Blocks()[0].Hash||!block.VerifyHash(){t.Fatal("invalid candidate block")}
	if ledger.Height()!=0{t.Fatal("producer must not commit blocks")}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if ledger.Account(AccountID(recipient)).Balance!=25{t.Fatal("applied block state is incorrect")}
}

func TestBlockProducerRejectsNonceGapAndLimits(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),map[string]uint64{AccountID(pub):100})
	if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:1,Nonce:2}
	if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger}
	if _,err:=producer.Produce([]Transaction{tx},1);err!=ErrBlockProductionNonce{t.Fatalf("expected nonce gap rejection, got %v",err)}
	tx.Nonce=1
	if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
	producer.Limits.MaxTransactions=0
	producer.Limits.MaxEncodedBytes=1
	if _,err:=producer.Produce([]Transaction{tx},1);err!=ErrBlockProductionLimit{t.Fatalf("expected byte limit rejection, got %v",err)}
	if _,err:=producer.Produce([]Transaction{tx},-1);err!=ErrInvalidBlockTimestamp{t.Fatalf("expected timestamp rejection, got %v",err)}
}

func TestFeeAwareTransactionSurvivesPersistentRecovery(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	path:=filepath.Join(t.TempDir(),"ledger.json")
	ledger,err:=OpenPersistentLedger(path,map[string]uint64{AccountID(pub):100});if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:3,Nonce:1}
	if err:=tx.SignFeeAware(priv,20,2);err!=nil{t.Fatal(err)}
	block,err:=(BlockProducer{Ledger:ledger}).Produce([]Transaction{tx},1);if err!=nil{t.Fatal(err)}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	reopened,err:=OpenPersistentLedger(path,map[string]uint64{AccountID(pub):100});if err!=nil{t.Fatal(err)}
	recovered,_,err:=reopened.TransactionByID(tx.ID());if err!=nil{t.Fatal(err)}
	if recovered.Version!=TransactionVersionFeeAware||recovered.FeeCapPerUnit!=20||recovered.TipPerUnit!=2{t.Fatalf("fee metadata lost during recovery: %+v",recovered)}
	if err:=recovered.Verify();err!=nil{t.Fatalf("recovered signature invalid: %v",err)}
}

func TestLedgerRejectsReplayAndNonceGap(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger:=NewLedger(map[string]uint64{AccountID(pub):100})
	makeTx:=func(nonce,amount uint64)Transaction{tx:=Transaction{Recipient:recipient,Amount:amount,Nonce:nonce};if err:=tx.Sign(priv);err!=nil{t.Fatal(err)};return tx}
	first:=makeTx(1,1)
	block:=NewBlock(1,ledger.Blocks()[0].Hash,[]Transaction{first})
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	for _,candidate:=range []struct{nonce,amount uint64}{{1,2},{3,1}}{
		tx:=makeTx(candidate.nonce,candidate.amount)
		next:=NewBlock(2,ledger.Blocks()[1].Hash,[]Transaction{tx})
		if err:=ledger.ApplyBlock(next);err!=ErrInvalidNonce{t.Fatalf("nonce %d: expected invalid nonce, got %v",candidate.nonce,err)}
	}
}

func TestBlockProducerCommitsNextValidatorSetFingerprint(t *testing.T) {
	ledger:=NewLedger(nil)
	fingerprint:="0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	producer:=BlockProducer{Ledger:ledger,NextValidatorSetFingerprint:fingerprint}
	block,err:=producer.Produce(nil,1)
	if err!=nil{t.Fatal(err)}
	if block.NextValidatorSetFingerprint!=fingerprint || block.Header().NextValidatorSetFingerprint!=fingerprint || !block.VerifyHash(){t.Fatal("candidate did not commit next validator-set fingerprint")}
	changed:=block.Header()
	changed.NextValidatorSetFingerprint="abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	if changed.VerifyHash(){t.Fatal("changed validator-set commitment retained original header hash")}
	producer.NextValidatorSetFingerprint="not-a-fingerprint"
	if _,err:=producer.Produce(nil,1);err!=ErrInvalidBlock{t.Fatalf("malformed next validator fingerprint accepted: %v",err)}
}


func TestBlockProducerBuildsCanonicalEconomicAction(t *testing.T){
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	validator,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger,err:=NewLedgerForChain("genesis-test",map[string]uint64{AccountID(pub):1000});if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:validator,Amount:10,Nonce:1}
	if err:=tx.SignEconomicForChain(priv,"genesis-test",ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=(BlockProducer{Ledger:ledger,ChainID:"genesis-test",ProducerPublicKey:pub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx},1)
	if err!=nil{t.Fatalf("integrated bond action rejected: %v",err)}
	if block.EconomicStateRoot==ledger.EconomicStateRoot(){t.Fatal("bond candidate did not commit changed economic state")}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if ledger.Account(AccountID(pub)).Balance!=910{t.Fatalf("bond amount or fee not deducted: %d",ledger.Account(AccountID(pub)).Balance)}
}

func TestBlockProducerPreservesExistingProducerBalanceWhenCollectingTips(t *testing.T) {
	senderPub,senderPriv,recipientPub,_:=economicTestKeys(t)
	producerPub,producerPriv,_,_:=economicTestKeys(t)
	chainID:="genesis-producer-tip-balance"
	ledger,err:=NewLedgerForChain(chainID,map[string]uint64{AccountID(senderPub):1000,AccountID(producerPub):500})
	if err!=nil{t.Fatal(err)}
	first:=Transaction{Recipient:recipientPub,Amount:10,Nonce:1}
	if err:=first.SignForChain(senderPriv,chainID,1000,2);err!=nil{t.Fatal(err)}
	second:=Transaction{Recipient:recipientPub,Amount:300,Nonce:1}
	if err:=second.SignForChain(producerPriv,chainID,1000,0);err!=nil{t.Fatal(err)}
	block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:producerPub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{first,second},1)
	if err!=nil{t.Fatalf("producer balance was not carried between transactions: %v",err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if got:=ledger.Account(AccountID(producerPub)).Balance;got!=280{t.Fatalf("producer balance=%d, want 280",got)}
}


func TestBlockProducerCommitsAndLedgerEnforcesAccountStateRoot(t *testing.T) {
 senderPub,senderPriv,err:=ed25519.GenerateKey(nil); if err!=nil { t.Fatal(err) }
 recipientPub,_,err:=ed25519.GenerateKey(nil); if err!=nil { t.Fatal(err) }
 chainID:="genesis-account-root-commitment"
 ledger,err:=NewLedgerForChain(chainID,map[string]uint64{AccountID(senderPub):100}); if err!=nil { t.Fatal(err) }
 tx:=Transaction{Recipient:recipientPub,Amount:17,Nonce:1}
 if err:=tx.SignForChain(senderPriv,chainID,1000,0); err!=nil { t.Fatal(err) }
 producer:=BlockProducer{Ledger:ledger,ChainID:chainID,FeePolicy:DefaultFeePolicy()}
 block,err:=producer.Produce([]Transaction{tx},1); if err!=nil { t.Fatal(err) }
 if block.AccountStateRoot=="" || block.AccountStateRoot!=block.Header().AccountStateRoot { t.Fatal("candidate does not expose its account-state commitment") }
 if err:=ledger.ApplyBlock(block); err!=nil { t.Fatalf("valid committed state root rejected: %v",err) }
 if got:=ledger.StateRoot(); got!=block.AccountStateRoot { t.Fatalf("committed root %s differs from executed state %s",block.AccountStateRoot,got) }

 second,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,FeePolicy:DefaultFeePolicy()}).Produce(nil,2)
 if err!=nil { t.Fatal(err) }
 second.AccountStateRoot=emptyAccountRootHexForTest()
 second.Hash=second.CalculateHash()
 if err:=ledger.ApplyBlock(second); err!=ErrInvalidBlock { t.Fatalf("tampered account-state commitment accepted: %v",err) }
}

func emptyAccountRootHexForTest() string { return "0000000000000000000000000000000000000000000000000000000000000000" }


func TestAccountStateRootIsPartOfBlockHash(t *testing.T) {
	ledger:=NewLedger(map[string]uint64{"alice":42})
	genesis:=ledger.Blocks()[0]
	if genesis.AccountStateRoot=="" || !genesis.VerifyHash() { t.Fatal("genesis account root is not committed") }
	changed:=genesis
	changed.AccountStateRoot="0000000000000000000000000000000000000000000000000000000000000000"
	if changed.VerifyHash() { t.Fatal("changing account-state root did not invalidate block hash") }
}
