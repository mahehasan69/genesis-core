package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/consensus"
)

func TestFourValidatorsAdvanceRoundFromNetworkedTimeoutQuorum(t *testing.T) {
	const chainID = "genesis-timeout-network-test"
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

	rootDir:=t.TempDir()
	nodes := make([]*Node, count)
	services := make([]*Service, count)
	drivers := make([]*consensus.Driver, count)
	received := make([]atomic.Int32, count)
	processErrors := make(chan error, 64)
	defer func(){
		for _,n:=range nodes { if n!=nil { _ = n.Close() } }
		for _,driver:=range drivers { if driver!=nil { _ = driver.Close() } }
	}()
	for i := 0; i < count; i++ {
		dir := filepath.Join(rootDir, fmt.Sprintf("validator-%d",i))
		driver, err := consensus.OpenDriver(consensus.DriverConfig{
			ChainID:chainID, Height:1, ValidatorSet:set, PrivateKey:keys[i],
			EnginePath:filepath.Join(dir,"engine.json"),
			SignerJournalPath:filepath.Join(dir,"signer.jsonl"),
			ValidateBlock:func(string)error{return nil},
		})
		if err != nil { t.Fatal(err) }
		drivers[i] = driver
		node, err := NewNode(chainID, keys[i], nil)
		if err != nil { t.Fatal(err) }
		nodes[i] = node
		d := driver
		services[i], err = NewService(ServiceConfig{
			Node:node, Validators:set,
			ProcessTimeout:func(m consensus.TimeoutMessage) error {
				received[i].Add(1)
				_, _, processErr := d.HandleTimeout(m)
				if processErr != nil { select { case processErrors <- fmt.Errorf("validator %d: %w", i, processErr): default: } }
				return processErr
			},
		})
		if err != nil { t.Fatal(err) }
		if err := node.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	}
	for i := 0; i < count; i++ {
		for j := i+1; j < count; j++ {
			if err := nodes[i].Connect(nodes[j].Addr()); err != nil { t.Fatal(err) }
		}
	}
	deadlinePeers := time.Now().Add(2*time.Second)
	for time.Now().Before(deadlinePeers) {
		ready := true
		for _, node := range nodes { if node.PeerCount() != count-1 { ready = false; break } }
		if ready { break }
		time.Sleep(10*time.Millisecond)
	}
	for i, node := range nodes { if node.PeerCount() != count-1 { t.Fatalf("node %d only connected to %d peers", i, node.PeerCount()) } }
	// First establish the same real prevote lock on every validator. Their
	// timeout messages must carry that quorum proof across the network.
	proposer := set.Proposer(1,0)
	proposerIndex := -1
	for i,key := range keys { if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerIndex=i; break } }
	if proposerIndex < 0 { t.Fatal("proposer key not found") }
	proposal, proposerVote, err := drivers[proposerIndex].Propose("locked-block")
	if err != nil { t.Fatal(err) }
	prevotes := make([]consensus.Vote,0,count)
	prevotes = append(prevotes,proposerVote)
	for i,driver := range drivers {
		if i == proposerIndex { continue }
		vote,err := driver.HandleProposal(proposal)
		if err != nil { t.Fatalf("validator %d handle proposal: %v",i,err) }
		prevotes = append(prevotes,vote)
	}
	for i,driver := range drivers {
		for _,vote := range prevotes {
			if string(vote.ValidatorPublicKey) == string(keys[i].Public().(ed25519.PublicKey)) { continue }
			if _,_,err := driver.HandleVote(vote); err != nil && err != consensus.ErrDuplicateVote {
				t.Fatalf("validator %d handle prevote: %v",i,err)
			}
		}
		if snapshot:=driver.Snapshot();snapshot.LockedHash!="locked-block" || snapshot.LockedRound!=0 {
			t.Fatalf("validator %d did not establish test lock: %+v",i,snapshot)
		}
	}
	// All validators persist their timeout for the same round before any
	// network delivery can cause a peer to advance into the next round.
	timeouts := make([]consensus.TimeoutMessage, count)
	for i := range drivers {
		timeout, _, _, err := drivers[i].Timeout()
		if err != nil { t.Fatal(err) }
		timeouts[i] = timeout
	}
	for i := range services {
		if err := services[i].BroadcastTimeout(timeouts[i]); err != nil { t.Fatal(err) }
	}
	deadline := time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		allAdvanced := true
		for _, driver := range drivers {
			if driver.Snapshot().Round != 1 { allAdvanced = false; break }
		}
		if allAdvanced { return }
		time.Sleep(10*time.Millisecond)
	}
	for i, driver := range drivers {
		if got := driver.Snapshot().Round; got != 1 {
			t.Fatalf("validator %d stayed in round %d; received=%d peers=%d errors=%v",i,got,received[i].Load(),nodes[i].PeerCount(),drainErrors(processErrors))
		}
	}
}

func drainErrors(ch chan error) []error {
	var out []error
	for { select { case err := <-ch: out = append(out, err); default: return out } }
}

 
func TestTimeoutEquivocationEvidenceRelaysAcrossAuthenticatedPeers(t *testing.T) {
	keys := make([]ed25519.PrivateKey, 4)
	validators := make([]consensus.Validator, 4)
	for i := range keys {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = priv
		validators[i] = consensus.Validator{PublicKey: pub, Power: 1}
	}
	set, err := consensus.NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	first := consensus.TimeoutMessage{ChainID:"genesis-timeout-evidence-test", Height:1, Round:0, LockedRound:-1}
	second := consensus.TimeoutMessage{ChainID:"genesis-timeout-evidence-test", Height:1, Round:0, LockedRound:0, LockedHash:"conflicting-lock"}
	for i := 0; i < 3; i++ {
		vote := consensus.Vote{ChainID:first.ChainID, Height:first.Height, Round:0, Step:consensus.Prevote, BlockHash:"conflicting-lock"}
		if err := consensus.SignVote(&vote, keys[i]); err != nil { t.Fatal(err) }
		second.LockProof = append(second.LockProof, vote)
	}
	if err := consensus.SignTimeout(&first, keys[0]); err != nil { t.Fatal(err) }
	if err := consensus.SignTimeout(&second, keys[0]); err != nil { t.Fatal(err) }
	evidence := consensus.TimeoutEquivocationEvidence{First:first, Second:second}
	if err := evidence.Verify(set, first.ChainID, first.Height); err != nil { t.Fatal(err) }

	nodeA, err := NewNode(first.ChainID, keys[1], nil)
	if err != nil { t.Fatal(err) }
	nodeB, err := NewNode(first.ChainID, keys[2], nil)
	if err != nil { t.Fatal(err) }
	got := make(chan consensus.TimeoutEquivocationEvidence, 1)
	serviceA, err := NewService(ServiceConfig{Node:nodeA, Validators:set})
	if err != nil { t.Fatal(err) }
	_, _ = serviceA, err
	_, err = NewService(ServiceConfig{Node:nodeB, Validators:set, ProcessTimeoutEvidence:func(item consensus.TimeoutEquivocationEvidence) error {
		got <- item
		return nil
	}})
	if err != nil { t.Fatal(err) }
	if err := nodeA.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	if err := nodeB.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer nodeA.Close()
	defer nodeB.Close()
	if err := nodeA.Connect(nodeB.Addr()); err != nil { t.Fatal(err) }
	if err := serviceA.BroadcastTimeoutEvidence(evidence); err != nil { t.Fatal(err) }
	select {
	case received := <-got:
		if received.First.ValidatorPublicKey[0] != evidence.First.ValidatorPublicKey[0] ||
			received.Second.LockedHash != "conflicting-lock" { t.Fatalf("unexpected evidence: %+v", received) }
	case <-time.After(3*time.Second):
		t.Fatal("peer did not receive timeout equivocation evidence")
	}
}


func TestValidatorAutomaticallyRelaysDetectedTimeoutEquivocation(t *testing.T) {
	const chainID="automatic-timeout-evidence"
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	first:=consensus.TimeoutMessage{ChainID:chainID,Height:1,Round:0,LockedRound:-1}
	second:=consensus.TimeoutMessage{ChainID:chainID,Height:1,Round:0,LockedRound:0,LockedHash:"block-A"}
	for i:=0;i<3;i++{vote:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:"block-A"};if err:=consensus.SignVote(&vote,keys[i]);err!=nil{t.Fatal(err)};second.LockProof=append(second.LockProof,vote)}
	if err:=consensus.SignTimeout(&first,keys[0]);err!=nil{t.Fatal(err)}
	if err:=consensus.SignTimeout(&second,keys[0]);err!=nil{t.Fatal(err)}
	evidence:=consensus.TimeoutEquivocationEvidence{First:first,Second:second}
	if err:=evidence.Verify(set,chainID,1);err!=nil{t.Fatal(err)}
	incoming:=consensus.TimeoutMessage{ChainID:chainID,Height:1,Round:0,LockedRound:-1}
	if err:=consensus.SignTimeout(&incoming,keys[1]);err!=nil{t.Fatal(err)}
	nodes:=make([]*Node,3);services:=make([]*Service,3)
	received:=make(chan consensus.TimeoutEquivocationEvidence,1)
	for i:=range nodes{
		var transport ed25519.PrivateKey
		if i==0{transport=keys[1]}else{_,transport,_=ed25519.GenerateKey(rand.Reader)}
		node,err:=NewNode(chainID,transport,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=node;cfg:=ServiceConfig{Node:node,Validators:set}
		if i==1{cfg.ProcessTimeout=func(consensus.TimeoutMessage)error{return consensus.ErrEquivocation};cfg.LoadTimeoutEvidence=func()[]consensus.TimeoutEquivocationEvidence{return []consensus.TimeoutEquivocationEvidence{evidence}}}
		if i==2{cfg.ProcessTimeoutEvidence=func(item consensus.TimeoutEquivocationEvidence)error{received<-item;return nil}}
		services[i],err=NewService(cfg);if err!=nil{t.Fatal(err)}
		if err=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,node:=range nodes{_ = node.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastTimeout(incoming);err!=nil{t.Fatal(err)}
	select{case got:=<-received:if err:=got.Verify(set,chainID,1);err!=nil{t.Fatal(err)}
	case <-time.After(3*time.Second):t.Fatal("validator did not automatically relay timeout equivocation evidence")}
}
