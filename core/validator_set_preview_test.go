package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func signJailSetVote(chainID string,height uint64,hash string,validator ed25519.PublicKey,private ed25519.PrivateKey)economics.SignedVoteEvidence{
	vote:=economics.SignedVoteEvidence{ChainID:chainID,Height:height,Round:0,Step:2,BlockHash:hash,ValidatorPublicKey:append([]byte(nil),validator...)}
	data:=[]byte("GENESIS-CONSENSUS-VOTE-v0.3")
	appendField:=func(value []byte){var size [4]byte;binary.BigEndian.PutUint32(size[:],uint32(len(value)));data=append(data,size[:]...);data=append(data,value...)}
	appendField([]byte(vote.ChainID));var n [8]byte;binary.BigEndian.PutUint64(n[:],vote.Height);data=append(data,n[:]...);binary.BigEndian.PutUint64(n[:],vote.Round);data=append(data,n[:]...)
	data=append(data,vote.Step);appendField([]byte(vote.BlockHash));appendField(vote.ValidatorPublicKey)
	vote.Signature=ed25519.Sign(private,data);return vote
}

func TestBlockProducerCommitsStakeDerivedValidatorSetAndExcludesJailedValidator(t *testing.T){
	validatorA,privateA,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	validatorB,privateB,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	reporter,reporterPrivate,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	chainID:="stake-derived-validator-set"
	policy:=economics.NoIssuancePolicy();policy.MinSelfBond=1;policy.MaxValidators=2;policy.DoubleSignJailBlocks=3
	allocations:=map[string]uint64{AccountID(validatorA):10000,AccountID(validatorB):10000,AccountID(reporter):10000}
	genesisValidators:=[]GenesisValidator{{PublicKey:validatorA,Power:1},{PublicKey:validatorB,Power:1}}
	ledger,err:=NewLedgerForChainWithEconomicPolicyAndValidators(chainID,allocations,policy,genesisValidators);if err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:validatorA,FeePolicy:DefaultFeePolicy()}
	bondA:=Transaction{Recipient:validatorA,Amount:100,Nonce:1};if err:=bondA.SignEconomicForChain(privateA,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	bondB:=Transaction{Recipient:validatorB,Amount:100,Nonce:1};if err:=bondB.SignEconomicForChain(privateB,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block1,err:=producer.Produce([]Transaction{bondA,bondB},1);if err!=nil{t.Fatal(err)}
	expectedSet,expectedFingerprint,err:=ledger.ValidatorSetForTransactions([]Transaction{bondA,bondB},1);if err!=nil{t.Fatal(err)}
	if len(expectedSet)!=2||block1.NextValidatorSetFingerprint!=expectedFingerprint{t.Fatalf("block did not commit stake-derived validator set: %+v %s",expectedSet,block1.NextValidatorSetFingerprint)}
	if err=ledger.ApplyBlock(block1);err!=nil{t.Fatal(err)}

	entries:=[]economics.ValidatorSetEntry{{PublicKey:append([]byte(nil),validatorA...),Power:1},{PublicKey:append([]byte(nil),validatorB...),Power:1}}
	genesisFingerprint,err:=economics.CalculateValidatorSetFingerprint(entries);if err!=nil{t.Fatal(err)}
	evidence:=economics.DoubleSignEvidence{First:signJailSetVote(chainID,1,"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",validatorA,privateA),Second:signJailSetVote(chainID,1,"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",validatorA,privateA),ValidatorSet:entries,ValidatorSetFingerprint:genesisFingerprint}
	report:=Transaction{Nonce:1};if err:=report.SignDoubleSignReportForChain(reporterPrivate,chainID,evidence,1000,0);err!=nil{t.Fatal(err)}
	block2,err:=producer.Produce([]Transaction{report},2);if err!=nil{t.Fatal(err)}
	nextSet,nextFingerprint,err:=ledger.ValidatorSetForTransactions([]Transaction{report},2);if err!=nil{t.Fatal(err)}
	if len(nextSet)!=1||string(nextSet[0].PublicKey)!=string(validatorB)||block2.NextValidatorSetFingerprint!=nextFingerprint{t.Fatalf("jailed validator remained in next set: %+v",nextSet)}
	if err=ledger.ApplyBlock(block2);err!=nil{t.Fatal(err)}
	preview,previewFingerprint,err:=ledger.ValidatorSetForTransactions(nil,3);if err!=nil{t.Fatal(err)}
	if len(preview)!=1||string(preview[0].PublicKey)!=string(validatorB)||previewFingerprint!=block2.NextValidatorSetFingerprint{t.Fatalf("post-slash validator preview mismatch: %+v",preview)}
}


func TestBoltLedgerExposesStakeDerivedValidatorSetPreview(t *testing.T) {
	validator, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	chainID := "bolt-stake-derived-preview"
	ledger, err := OpenBoltLedgerForChain(filepath.Join(t.TempDir(), "ledger.db"), chainID, map[string]uint64{AccountID(validator): 2_000})
	if err != nil { t.Fatal(err) }
	defer ledger.Close()

	bond := Transaction{Recipient: validator, Amount: 1_000, Nonce: 1}
	if err := bond.SignEconomicForChain(privateKey, chainID, ActionBond, 1_000, 0); err != nil { t.Fatal(err) }
	producer := BlockProducer{Ledger: ledger, ChainID: chainID, ProducerPublicKey: validator, FeePolicy: DefaultFeePolicy()}
	block, err := producer.Produce([]Transaction{bond}, 1)
	if err != nil { t.Fatalf("bbolt-backed block production failed: %v", err) }

	validators, fingerprint, err := ledger.ValidatorSetForTransactions([]Transaction{bond}, 1)
	if err != nil { t.Fatalf("bbolt validator-set preview failed: %v", err) }
	if len(validators) != 1 || fingerprint == "" || block.NextValidatorSetFingerprint != fingerprint {
		t.Fatalf("bbolt preview did not match candidate commitment: validators=%+v fingerprint=%q block=%q", validators, fingerprint, block.NextValidatorSetFingerprint)
	}
	if err := ledger.ApplyBlock(block); err != nil { t.Fatalf("apply bbolt candidate: %v", err) }

	activePreview, activeFingerprint, err := ledger.ValidatorSetForTransactions(nil, 2)
	if err != nil { t.Fatalf("bbolt post-commit preview failed: %v", err) }
	if len(activePreview) != 1 || activeFingerprint != fingerprint {
		t.Fatalf("bbolt preview changed after commit: validators=%+v fingerprint=%q", activePreview, activeFingerprint)
	}
}


func TestCanonicalLedgerRejectsForgedStakeDerivedValidatorSetCommitment(t *testing.T) {
	ownerPub, ownerPriv, _, _ := economicTestKeys(t)
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	chainID := "stake-derived-validator-commitment"
	ledger, err := NewLedgerForChain(chainID, map[string]uint64{AccountID(ownerPub): 2_000})
	if err != nil { t.Fatal(err) }
	tx := Transaction{Recipient: ownerPub, Amount: 1_000, Nonce: 1}
	if err := tx.SignEconomicForChain(ownerPriv, chainID, ActionBond, 1_000, 0); err != nil { t.Fatal(err) }
	producer := BlockProducer{Ledger: ledger, ChainID: chainID, ProducerPublicKey: ownerPub, FeePolicy: DefaultFeePolicy()}
	block, err := producer.Produce([]Transaction{tx}, 1)
	if err != nil { t.Fatalf("produce canonical candidate: %v", err) }
	if block.NextValidatorSetFingerprint == "" { t.Fatal("producer omitted stake-derived validator set fingerprint") }

	for name, fingerprint := range map[string]string{
		"omitted": "",
		"forged": func() string {
			value, err := CalculateValidatorSetFingerprint([]GenesisValidator{{PublicKey: otherPub, Power: 1}})
			if err != nil { t.Fatal(err) }
			return value
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			candidate := cloneBlockData(block)
			candidate.NextValidatorSetFingerprint = fingerprint
			candidate.Hash = candidate.CalculateHash()
			if err := ledger.ApplyBlock(candidate); err == nil {
				t.Fatal("block with a missing or forged stake-derived validator commitment was accepted")
			}
			if ledger.Height() != 0 || ledger.Account(AccountID(ownerPub)).Balance != 2_000 {
				t.Fatal("rejected validator-set commitment mutated canonical ledger")
			}
		})
	}

	if err := ledger.ApplyBlock(block); err != nil {
		t.Fatalf("canonical stake-derived validator commitment rejected: %v", err)
	}
	if ledger.Height() != 1 { t.Fatal("valid block was not committed") }
}


func TestPersistentLedgerExposesStakeDerivedValidatorSetPreview(t *testing.T) {
	validator, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	chainID := "json-stake-derived-preview"
	ledger, err := OpenPersistentLedgerForChain(filepath.Join(t.TempDir(), "ledger.json"), chainID, map[string]uint64{AccountID(validator): 2_000})
	if err != nil { t.Fatal(err) }

	bond := Transaction{Recipient: validator, Amount: 1_000, Nonce: 1}
	if err := bond.SignEconomicForChain(privateKey, chainID, ActionBond, 1_000, 0); err != nil { t.Fatal(err) }
	producer := BlockProducer{Ledger: ledger, ChainID: chainID, ProducerPublicKey: validator, FeePolicy: DefaultFeePolicy()}
	block, err := producer.Produce([]Transaction{bond}, 1)
	if err != nil { t.Fatalf("JSON-backed block production failed: %v", err) }

	validators, fingerprint, err := ledger.ValidatorSetForTransactions([]Transaction{bond}, 1)
	if err != nil { t.Fatalf("JSON validator-set preview failed: %v", err) }
	if len(validators) != 1 || fingerprint == "" || block.NextValidatorSetFingerprint != fingerprint {
		t.Fatalf("JSON preview did not match candidate commitment: validators=%+v fingerprint=%q block=%q", validators, fingerprint, block.NextValidatorSetFingerprint)
	}
	if err := ledger.ApplyBlock(block); err != nil { t.Fatalf("apply JSON candidate: %v", err) }

	activePreview, activeFingerprint, err := ledger.ValidatorSetForTransactions(nil, 2)
	if err != nil { t.Fatalf("JSON post-commit preview failed: %v", err) }
	if len(activePreview) != 1 || activeFingerprint != fingerprint {
		t.Fatalf("JSON preview changed after commit: validators=%+v fingerprint=%q", activePreview, activeFingerprint)
	}
}
