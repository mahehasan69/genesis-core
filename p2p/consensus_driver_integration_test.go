package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"sync/atomic"
	"strings"
	"fmt"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/consensus"
)

func TestFourValidatorDriversReachCommitOverAuthenticatedTCP(t *testing.T) {
	const chainID = "genesis-network-consensus-test"
	const count = 4
	blockHash := strings.Repeat("a",64)
	keys := make([]ed25519.PrivateKey, count)
	validators := make([]consensus.Validator, count)
	for i := range keys {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = priv
		validators[i] = consensus.Validator{PublicKey: pub, Power: 1}
	}
	set, err := consensus.NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }

	nodes := make([]*Node, count)
	services := make([]*Service, count)
	drivers := make([]*consensus.Driver, count)
	commits := make([]atomic.Int32, count)
	certificates := make([]atomic.Int32, count)
	prevoteCounts := make([]atomic.Int32, count)
	precommitCounts := make([]atomic.Int32, count)
	processErrors := make(chan error, 128)
	for i := 0; i < count; i++ {
		dir := filepath.Join(t.TempDir(), "validator")
		drivers[i], err = consensus.OpenDriver(consensus.DriverConfig{
			ChainID: chainID, Height: 1, ValidatorSet: set, PrivateKey: keys[i],
			EnginePath: filepath.Join(dir, "engine.json"),
			SignerJournalPath: filepath.Join(dir, "signer.jsonl"),
			ValidateBlock: func(hash string) error {
				if hash != blockHash { t.Errorf("unexpected block hash %q", hash) }
				return nil
			},
		})
		if err != nil { t.Fatal(err) }
		defer drivers[i].Close()

		node, nodeErr := NewNode(chainID, keys[i], nil)
		if nodeErr != nil { t.Fatal(nodeErr) }
		nodes[i] = node
		driver := drivers[i]
		idx := i
		service, serviceErr := NewService(ServiceConfig{
			Node: node,
			Validators: set,
			ProcessProposal: func(p consensus.Proposal) (*consensus.Vote, error) {
				v, e := driver.HandleProposal(p)
				if e != nil { return nil, e }
				return &v, nil
			},
			ProcessVote: func(v consensus.Vote) (*consensus.Vote, consensus.Action, error) {
				if v.Step == consensus.Prevote { prevoteCounts[idx].Add(1) } else if v.Step == consensus.Precommit { precommitCounts[idx].Add(1) }
				out, action, processErr := driver.HandleVote(v)
				if processErr != nil { select { case processErrors <- fmt.Errorf("validator %d step %d: %w", idx, v.Step, processErr): default: } }
				return out, action, processErr
			},
			OnConsensusCommit: func(action consensus.Action) error {
				if action.Height != 1 || action.BlockHash != blockHash {
					t.Errorf("validator %d received unexpected commit: %+v", idx, action)
					return consensus.ErrInvalidVote
				}
				commits[idx].Add(1)
				return nil
			},
			LoadCommitCertificate: func(height uint64, blockHash string) (consensus.CommitCertificate,error) { certificate,err:=driver.CommitCertificate(); if err!=nil{t.Errorf("load commit certificate at validator %d: %v",idx,err);return consensus.CommitCertificate{},err}; if certificate.Height!=height || certificate.BlockHash!=blockHash{t.Errorf("validator %d returned mismatched certificate height/hash %d/%s for %d/%s",idx,certificate.Height,certificate.BlockHash,height,blockHash);return consensus.CommitCertificate{},consensus.ErrInvalidCommitCertificate}; return certificate,nil },
			ProcessCommitCertificate: func(certificate consensus.CommitCertificate) error {
				if err := certificate.Verify(set); err != nil { return err }
				if certificate.BlockHash != blockHash || certificate.Height != 1 { return consensus.ErrInvalidCommitCertificate }
				certificates[idx].Add(1)
				return nil
			},
		})
		if serviceErr != nil { t.Fatal(serviceErr) }
		services[i] = service
		if err := node.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	}
	defer func() { for _, node := range nodes { _ = node.Close() } }()

	// Fully connect the four validators so every signed consensus message
	// has a route to every other validator.
	for i := 0; i < count; i++ {
		for j := i + 1; j < count; j++ {
			if err := nodes[i].Connect(nodes[j].Addr()); err != nil { t.Fatal(err) }
		}
	}
	proposer := set.Proposer(1, 0)
	proposerIndex := -1
	for i, key := range keys {
		if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerIndex = i }
	}
	if proposerIndex < 0 { t.Fatal("could not identify deterministic proposer") }
	proposal, prevote, err := drivers[proposerIndex].Propose(blockHash)
	if err != nil { t.Fatal(err) }
	if err := services[proposerIndex].BroadcastProposal(proposal); err != nil { t.Fatal(err) }
	if err := services[proposerIndex].BroadcastVote(prevote); err != nil { t.Fatal(err) }

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		allCommitted := true
		for i := range commits {
			if commits[i].Load() == 0 { allCommitted = false; break }
		}
		if allCommitted { break }
		time.Sleep(10 * time.Millisecond)
	}
	for i := range commits {
		if commits[i].Load() == 0 {
			t.Fatalf("validator %d did not observe a quorum commit (commits=%d/%d/%d/%d prevotes=%d/%d/%d/%d precommits=%d/%d/%d/%d errors=%v)",
				i, commits[0].Load(), commits[1].Load(), commits[2].Load(), commits[3].Load(),
				prevoteCounts[0].Load(), prevoteCounts[1].Load(), prevoteCounts[2].Load(), prevoteCounts[3].Load(),
				precommitCounts[0].Load(), precommitCounts[1].Load(), precommitCounts[2].Load(), precommitCounts[3].Load(),
				drainConsensusErrors(processErrors))
		}
		deadline := time.Now().Add(5*time.Second)
		for certificates[i].Load()==0 && time.Now().Before(deadline) { time.Sleep(10*time.Millisecond) }
		if certificates[i].Load()==0 { t.Fatalf("validator %d did not receive verified commit certificate",i) }
		snapshot := drivers[i].Snapshot()
		if snapshot.CommittedHash != blockHash {
			t.Fatalf("validator %d durable state did not commit: %+v", i, snapshot)
		}
	}
}

func drainConsensusErrors(ch chan error) []error {
	var out []error
	for { select { case err := <-ch: out = append(out, err); default: return out } }
}


func TestNilVotesPropagateAcrossAuthenticatedValidatorNetwork(t *testing.T) {
	const chainID = "genesis-network-nil-vote-test"
	const count = 4
	keys := make([]ed25519.PrivateKey, count)
	validators := make([]consensus.Validator, count)
	for i := range keys {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = priv
		validators[i] = consensus.Validator{PublicKey:pub, Power:1}
	}
	set, err := consensus.NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	nodes := make([]*Node, count)
	services := make([]*Service, count)
	drivers := make([]*consensus.Driver, count)
	nilPrecommitsReceived := make([]atomic.Int32, count)
	commits := make([]atomic.Int32, count)
	for i := 0; i < count; i++ {
		dir := filepath.Join(t.TempDir(), "validator")
		drivers[i], err = consensus.OpenDriver(consensus.DriverConfig{
			ChainID:chainID, Height:1, ValidatorSet:set, PrivateKey:keys[i],
			EnginePath:filepath.Join(dir,"engine.json"),
			SignerJournalPath:filepath.Join(dir,"signer.jsonl"),
			ValidateBlock:func(string)error{return nil},
		})
		if err != nil { t.Fatal(err) }
		defer drivers[i].Close()
		node, err := NewNode(chainID, keys[i], nil)
		if err != nil { t.Fatal(err) }
		nodes[i] = node
		idx, driver := i, drivers[i]
		services[i], err = NewService(ServiceConfig{
			Node:node, Validators:set,
			ProcessVote:func(v consensus.Vote)(*consensus.Vote,consensus.Action,error) {
				if v.IsNil() && v.Step == consensus.Precommit { nilPrecommitsReceived[idx].Add(1) }
				return driver.HandleVote(v)
			},
			OnConsensusCommit:func(consensus.Action)error { commits[idx].Add(1); return nil },
		})
		if err != nil { t.Fatal(err) }
		if err = node.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	}
	defer func(){ for _, node := range nodes { _ = node.Close() } }()
	for i:=0;i<count;i++ {
		for j:=i+1;j<count;j++ {
			if err:=nodes[i].Connect(nodes[j].Addr());err!=nil{t.Fatal(err)}
		}
	}
	localPrevotes := make([]consensus.Vote, count)
	for i:=0;i<count;i++ {
		prevote, precommit, err := drivers[i].PrevoteNil()
		if err != nil { t.Fatal(err) }
		if precommit != nil { t.Fatal("single local nil prevote unexpectedly reached quorum") }
		localPrevotes[i] = prevote
	}
	for i:=0;i<count;i++ {
		if err := services[i].BroadcastVote(localPrevotes[i]); err != nil { t.Fatal(err) }
	}
	deadline:=time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		allObserved:=true
		for i:=0;i<count;i++ { if nilPrecommitsReceived[i].Load()==0 { allObserved=false; break } }
		if allObserved { break }
		time.Sleep(10*time.Millisecond)
	}
	for i:=0;i<count;i++ {
		if nilPrecommitsReceived[i].Load()==0 { t.Fatalf("validator %d did not receive relayed nil precommit",i) }
		if commits[i].Load()!=0 { t.Fatalf("validator %d committed on nil votes",i) }
		snapshot:=drivers[i].Snapshot()
		if snapshot.LockedHash!="" || snapshot.CommittedHash!="" { t.Fatalf("validator %d created lock/commit from nil votes: %+v",i,snapshot) }
	}
}
