package p2p

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

func TestCertifiedBlockBatchVerifiesBeforeApply(t *testing.T) {
	chainID := "certified-sync-chain"
	validators := make([]consensus.Validator, 4)
	keys := make([]ed25519.PrivateKey, 4)
	for i := range validators {
		pub, key := keyPair(t)
		validators[i] = consensus.Validator{PublicKey:pub, Power:1}
		keys[i] = key
	}
	set, err := consensus.NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(1, "previous", nil)
	var votes []consensus.Vote
	for i := 0; i < 3; i++ {
		vote := consensus.Vote{ChainID:chainID, Height:1, Round:0, Step:consensus.Precommit, BlockHash:block.Hash}
		if err := consensus.SignVote(&vote, keys[i]); err != nil { t.Fatal(err) }
		votes = append(votes, vote)
	}
	certificate, err := consensus.BuildCommitCertificate(votes, set, chainID, 1, 0, block.Hash)
	if err != nil { t.Fatal(err) }

	served := testNode(t, chainID, nil)
	requester := testNode(t, chainID, nil)
	applied := make(chan []CertifiedBlock, 1)
	_, err = NewService(ServiceConfig{
		Node:served, Validators:set, RequireCertifiedSync:true,
		BlocksFrom:func(uint64, int)([]core.Block,error){ return []core.Block{block},nil },
		LoadCommitCertificate:func(uint64, string)(consensus.CommitCertificate,error){ return certificate,nil },
	})
	if err != nil { t.Fatal(err) }
	_, err = NewService(ServiceConfig{
		Node:requester, Validators:set, RequireCertifiedSync:true,
		SyncAnchor:func()(uint64,string,error){ return 1,"previous",nil },
		ValidatorSetForHeight:func(uint64)(*consensus.ValidatorSet,error){ return set,nil },
		ApplyCertifiedBatch:func(batch []CertifiedBlock)error{ applied<-batch; return nil },
	})
	if err != nil { t.Fatal(err) }
	if err=served.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer served.Close(); defer requester.Close()
	if err=requester.Connect(served.Addr());err!=nil{t.Fatal(err)}
	if err=requester.Broadcast(MessageBlockRequest,struct{FromHeight uint64}{1});err!=nil{t.Fatal(err)}
	select {
	case batch:=<-applied:
		if len(batch)!=1 || batch[0].Block.Hash!=block.Hash { t.Fatalf("unexpected certified batch: %+v",batch) }
	case <-time.After(2*time.Second): t.Fatal("certified block batch was not applied")
	}
}
