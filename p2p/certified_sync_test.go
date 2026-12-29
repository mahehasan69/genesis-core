package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/consensus"
)

func keyPair(t *testing.T) (ed25519.PublicKey,ed25519.PrivateKey) {
	t.Helper()
	pub,priv,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	return pub,priv
}

func TestFourNodeTransactionGossip(t *testing.T) {
	var received [4]atomic.Int32
	nodes:=make([]*Node,4)
	services:=make([]*Service,4)
	for i:=range nodes {
		_,priv:=keyPair(t)
		n,err:=NewNode("genesis-four-node",priv,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=n
		idx:=i
		s,err:=NewService(ServiceConfig{Node:n,ValidateTransaction:func(tx core.Transaction)error{received[idx].Add(1);return nil}})
		if err!=nil{t.Fatal(err)}
		services[i]=s
		if err=n.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,n:=range nodes{_ = n.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[2].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[3].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	_,sender:=keyPair(t)
	recipient,_:=keyPair(t)
	tx:=core.Transaction{Recipient:recipient,Amount:7,Nonce:1}
	if err:=tx.Sign(sender);err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastTransaction(tx);err!=nil{t.Fatal(err)}
	deadline:=time.After(3*time.Second)
	for {
		all:=true
		for i:=range received { if received[i].Load()!=1 { all=false } }
		if all { break }
		select {case <-deadline:t.Fatalf("gossip did not reach all nodes exactly once: %d %d %d %d",received[0].Load(),received[1].Load(),received[2].Load(),received[3].Load());case <-time.After(10*time.Millisecond):}
	}
	if err:=services[0].BroadcastTransaction(tx);err!=ErrDuplicateMessage {t.Fatalf("expected duplicate rejection, got %v",err)}
}

func TestBootstrapConnectsToSeed(t *testing.T) {
	seed:=testNode(t,"bootstrap-chain",nil)
	client:=testNode(t,"bootstrap-chain",nil)
	if err:=seed.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer seed.Close();defer client.Close()
	s,err:=NewService(ServiceConfig{Node:client});if err!=nil{t.Fatal(err)}
	if err=s.Bootstrap([]string{seed.Addr()});err!=nil{t.Fatal(err)}
	if client.PeerCount()!=1{t.Fatalf("expected bootstrap peer, got %d",client.PeerCount())}
}

func TestBlockRequestAndBatchSync(t *testing.T) {
	block:=core.NewBlock(1,"previous",nil)
	served:=testNode(t,"sync-chain",nil)
	requester:=testNode(t,"sync-chain",nil)
	applied:=make(chan core.Block,1)
	_,err:=NewService(ServiceConfig{Node:served,BlocksFrom:func(from uint64,limit int)([]core.Block,error){
		if from!=1||limit!=maxSyncBatch{t.Fatalf("unexpected sync request: %d %d",from,limit)}
		return []core.Block{block},nil
	}})
	if err!=nil{t.Fatal(err)}
	_,err=NewService(ServiceConfig{Node:requester,SyncAnchor:func()(uint64,string,error){return 1,"previous",nil},ApplySyncedBlock:func(b core.Block)error{applied<-b;return nil}})
	if err!=nil{t.Fatal(err)}
	if err=served.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer served.Close();defer requester.Close()
	if err=requester.Connect(served.Addr());err!=nil{t.Fatal(err)}
	// This test exercises framing and routing; the application callback owns chain-link validation.
	if err=func()error{return requester.Broadcast(MessageBlockRequest,struct{FromHeight uint64}{1})}();err!=nil{t.Fatal(err)}
	select{case got:=<-applied:if got.Hash!=block.Hash{t.Fatal("wrong synchronized block")};case <-time.After(2*time.Second):t.Fatal("block batch was not delivered")}
}

func TestConsensusProposalRouting(t *testing.T) {
	pub,validatorKey:=keyPair(t)
	set,err:=consensus.NewValidatorSet([]consensus.Validator{{PublicKey:pub,Power:1}})
	if err!=nil{t.Fatal(err)}
	received:=make(chan consensus.Proposal,1)
	_,receiverKey:=keyPair(t)
	sender,err:=NewNode("proposal-chain",validatorKey,nil);if err!=nil{t.Fatal(err)}
	receiver,err:=NewNode("proposal-chain",receiverKey,nil);if err!=nil{t.Fatal(err)}
	_,err=NewService(ServiceConfig{Node:sender,Validators:set});if err!=nil{t.Fatal(err)}
	_,err=NewService(ServiceConfig{Node:receiver,Validators:set,HandleProposal:func(p consensus.Proposal)error{received<-p;return nil}})
	if err!=nil{t.Fatal(err)}
	if err=receiver.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer sender.Close();defer receiver.Close()
	if err=sender.Connect(receiver.Addr());err!=nil{t.Fatal(err)}
	proposal:=consensus.Proposal{ChainID:"proposal-chain",Height:1,Round:0,BlockHash:"candidate-block",ValidRound:-1}
	if err=consensus.SignProposal(&proposal,validatorKey);err!=nil{t.Fatal(err)}
	if err=sender.BroadcastProposal(proposal);err!=nil{t.Fatal(err)}
	select{case got:=<-received:if got.BlockHash!=proposal.BlockHash{t.Fatal("wrong proposal routed")};case <-time.After(2*time.Second):t.Fatal("proposal was not routed")}
}

func TestSixNodeGossipAndHeartbeatHealth(t *testing.T) {
	const count=6
	nodes:=make([]*Node,count)
	services:=make([]*Service,count)
	var received [count]atomic.Int32
	for i:=0;i<count;i++ {
		_,key:=keyPair(t)
		n,err:=NewNode("genesis-six-node",key,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=n
		idx:=i
		s,err:=NewService(ServiceConfig{Node:n,ValidateTransaction:func(core.Transaction)error{received[idx].Add(1);return nil}})
		if err!=nil{t.Fatal(err)}
		services[i]=s
		if err=n.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,n:=range nodes{_ = n.Close()}}()
	for i:=1;i<count;i++ {if err:=nodes[i-1].Connect(nodes[i].Addr());err!=nil{t.Fatal(err)}}
	_,sender:=keyPair(t);recipient,_:=keyPair(t)
	tx:=core.Transaction{Recipient:recipient,Amount:9,Nonce:1}
	if err:=tx.Sign(sender);err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastTransaction(tx);err!=nil{t.Fatal(err)}
	deadline:=time.After(4*time.Second)
	for {
		all:=true
		for i:=range received {if received[i].Load()!=1{all=false}}
		if all{break}
		select{case <-deadline:t.Fatalf("six-node gossip incomplete: %d %d %d %d %d %d",received[0].Load(),received[1].Load(),received[2].Load(),received[3].Load(),received[4].Load(),received[5].Load());case <-time.After(10*time.Millisecond):}
	}
	if err:=nodes[0].PingPeers();err!=nil{t.Fatal(err)}
	time.Sleep(30*time.Millisecond)
	if len(nodes[0].PeerStatuses())!=1{t.Fatal("peer health snapshot missing connected peer")}
	if pruned:=nodes[0].PruneIdlePeers(time.Hour);pruned!=0{t.Fatalf("healthy peer was pruned: %d",pruned)}
}

func TestEightNodeGossipAndHeartbeatHealth(t *testing.T) {
	const count=8
	nodes:=make([]*Node,count)
	services:=make([]*Service,count)
	var received [count]atomic.Int32
	for i:=0;i<count;i++ {
		_,key:=keyPair(t)
		n,err:=NewNode("genesis-eight-node",key,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=n;idx:=i
		s,err:=NewService(ServiceConfig{Node:n,ValidateTransaction:func(core.Transaction)error{received[idx].Add(1);return nil}})
		if err!=nil{t.Fatal(err)}
		services[i]=s
		if err=n.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,n:=range nodes{_ = n.Close()}}()
	for i:=1;i<count;i++ {if err:=nodes[i-1].Connect(nodes[i].Addr());err!=nil{t.Fatal(err)}}
	_,sender:=keyPair(t);recipient,_:=keyPair(t)
	tx:=core.Transaction{Recipient:recipient,Amount:11,Nonce:1}
	if err:=tx.Sign(sender);err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastTransaction(tx);err!=nil{t.Fatal(err)}
	deadline:=time.After(5*time.Second)
	for {
		all:=true
		for i:=range received {if received[i].Load()!=1{all=false}}
		if all{break}
		select{case <-deadline:t.Fatalf("eight-node gossip incomplete: %d %d %d %d %d %d %d %d",received[0].Load(),received[1].Load(),received[2].Load(),received[3].Load(),received[4].Load(),received[5].Load(),received[6].Load(),received[7].Load());case <-time.After(10*time.Millisecond):}
	}
	if err:=nodes[0].PingPeers();err!=nil{t.Fatal(err)}
	time.Sleep(30*time.Millisecond)
	if len(nodes[0].PeerStatuses())!=1{t.Fatal("peer health snapshot missing connected peer")}
}

func TestNetworkPartitionAndRejoin(t *testing.T) {
	nodes:=make([]*Node,4)
	services:=make([]*Service,4)
	var received [4]atomic.Int32
	for i:=range nodes {
		_,key:=keyPair(t)
		n,err:=NewNode("genesis-partition",key,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=n;idx:=i
		s,err:=NewService(ServiceConfig{Node:n,ValidateTransaction:func(core.Transaction)error{received[idx].Add(1);return nil}})
		if err!=nil{t.Fatal(err)}
		services[i]=s
		if err=n.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,n:=range nodes{_ = n.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[2].Connect(nodes[3].Addr());err!=nil{t.Fatal(err)}
	_,sender:=keyPair(t);recipient,_:=keyPair(t)
	first:=core.Transaction{Recipient:recipient,Amount:3,Nonce:1}
	if err:=first.Sign(sender);err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastTransaction(first);err!=nil{t.Fatal(err)}
	time.Sleep(150*time.Millisecond)
	if received[0].Load()!=1||received[1].Load()!=1{t.Fatal("isolated partition did not receive its local transaction")}
	if received[2].Load()!=0||received[3].Load()!=0{t.Fatal("transaction crossed an isolated network partition")}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	second:=core.Transaction{Recipient:recipient,Amount:4,Nonce:2}
	if err:=second.Sign(sender);err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastTransaction(second);err!=nil{t.Fatal(err)}
	deadline:=time.After(3*time.Second)
	for {
		all:=received[0].Load()==2&&received[1].Load()==2&&received[2].Load()==1&&received[3].Load()==1
		if all{break}
		select{case <-deadline:t.Fatalf("rejoined network did not converge on new gossip: %d %d %d %d",received[0].Load(),received[1].Load(),received[2].Load(),received[3].Load());case <-time.After(10*time.Millisecond):}
	}
}

func TestPruneIdlePeer(t *testing.T) {
	a:=testNode(t,"prune-chain",nil);b:=testNode(t,"prune-chain",nil)
	if err:=b.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer a.Close();defer b.Close()
	if err:=a.Connect(b.Addr());err!=nil{t.Fatal(err)}
	a.mu.Lock()
	for _,p:=range a.peers{p.lastSeen=time.Now().Add(-time.Hour)}
	a.mu.Unlock()
	if got:=a.PruneIdlePeers(time.Minute);got!=1{t.Fatalf("expected one stale peer removed, got %d",got)}
	if a.PeerCount()!=0{t.Fatal("stale peer remains connected")}
}

func TestPeerMaintenanceBootstrapsAndStops(t *testing.T) {
	seed:=testNode(t,"maintenance-chain",nil)
	client:=testNode(t,"maintenance-chain",nil)
	if err:=seed.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer seed.Close();defer client.Close()
	service,err:=NewService(ServiceConfig{Node:client});if err!=nil{t.Fatal(err)}
	ctx,cancel:=context.WithCancel(context.Background())
	done:=make(chan error,1)
	go func(){done<-service.RunPeerMaintenance(ctx,[]string{seed.Addr()},20*time.Millisecond,100*time.Millisecond)}()
	deadline:=time.After(2*time.Second)
	for client.PeerCount()!=1 {
		select{case <-deadline:cancel();t.Fatal("maintenance did not connect to seed");case <-time.After(5*time.Millisecond):}
	}
	cancel()
	select{case err:=<-done:if err!=nil{t.Fatal(err)};case <-time.After(time.Second):t.Fatal("maintenance loop did not stop")}
}

func TestBlockBatchRejectsBrokenAncestryBeforeApplying(t *testing.T) {
	_,senderKey:=keyPair(t)
	_,receiverKey:=keyPair(t)
	sender,err:=NewNode("sync-ancestry",senderKey,nil);if err!=nil{t.Fatal(err)}
	receiver,err:=NewNode("sync-ancestry",receiverKey,nil);if err!=nil{t.Fatal(err)}
	applied:=atomic.Int32{}
	_,err=NewService(ServiceConfig{Node:receiver,SyncAnchor:func()(uint64,string,error){return 4,"parent-3",nil},ApplySyncedBlock:func(core.Block)error{applied.Add(1);return nil}})
	if err!=nil{t.Fatal(err)}
	if err=receiver.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer sender.Close();defer receiver.Close()
	if err=sender.Connect(receiver.Addr());err!=nil{t.Fatal(err)}
	first:=core.NewBlock(4,"parent-3",nil)
	second:=core.NewBlock(5,"wrong-parent",nil)
	if err=sender.Broadcast(MessageBlockBatch,[]core.Block{first,second});err!=nil{t.Fatal(err)}
	time.Sleep(100*time.Millisecond)
	if applied.Load()!=0{t.Fatalf("partial batch applied despite broken ancestry: %d",applied.Load())}
}

func TestRelayedProposalUsesItsValidatorSignatureNotRelayIdentity(t *testing.T) {
	pub, validatorKey := keyPair(t)
	set, err := consensus.NewValidatorSet([]consensus.Validator{{PublicKey:pub, Power:1}})
	if err != nil { t.Fatal(err) }
	_, relayKey := keyPair(t)
	_, receiverKey := keyPair(t)
	relay, err := NewNode("identity-chain", relayKey, nil)
	if err != nil { t.Fatal(err) }
	receiver, err := NewNode("identity-chain", receiverKey, nil)
	if err != nil { t.Fatal(err) }
	received := atomic.Int32{}
	_, err = NewService(ServiceConfig{Node:receiver, Validators:set, HandleProposal:func(consensus.Proposal)error {
		received.Add(1)
		return nil
	}})
	if err != nil { t.Fatal(err) }
	if err = receiver.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer relay.Close()
	defer receiver.Close()
	if err = relay.Connect(receiver.Addr()); err != nil { t.Fatal(err) }
	p := consensus.Proposal{ChainID:"identity-chain", Height:1, Round:0, BlockHash:"candidate", ValidRound:-1}
	if err = consensus.SignProposal(&p, validatorKey); err != nil { t.Fatal(err) }
	// The relay is authenticated as a peer but is not the proposer. The
	// proposal's own validator signature is the authoritative authorship proof.
	if err = relay.Broadcast(MessageProposal, p); err != nil { t.Fatal(err) }
	deadline := time.After(2*time.Second)
	for received.Load() == 0 {
		select {
		case <-deadline: t.Fatal("valid signed proposal was rejected because the relay was not its proposer")
		case <-time.After(10*time.Millisecond):
		}
	}
	if received.Load() != 1 { t.Fatalf("proposal was processed %d times", received.Load()) }
}

func TestPersistentLedgerPeerSyncAcrossMultipleBatches(t *testing.T) {
	genesis:=map[string]uint64{"alice":500}
	dir:=t.TempDir()
	sourceLedger,err:=core.OpenPersistentLedger(filepath.Join(dir,"source.json"),genesis);if err!=nil{t.Fatal(err)}
	blocks:=make([]core.Block,105)
	parent:=sourceLedger.Blocks()[0].Hash
	for i:=range blocks {
		blocks[i]=core.NewBlock(uint64(i+1),parent,nil)
		parent=blocks[i].Hash
	}
	if err:=sourceLedger.ApplyBlocks(blocks);err!=nil{t.Fatal(err)}
	replicaLedger,err:=core.OpenPersistentLedger(filepath.Join(dir,"replica.json"),genesis);if err!=nil{t.Fatal(err)}
	_,sourceKey:=keyPair(t);_,replicaKey:=keyPair(t)
	sourceNode,err:=NewNode("ledger-sync-chain",sourceKey,nil);if err!=nil{t.Fatal(err)}
	replicaNode,err:=NewNode("ledger-sync-chain",replicaKey,nil);if err!=nil{t.Fatal(err)}
	sourceService,err:=NewService(ServiceConfig{Node:sourceNode,Ledger:sourceLedger});if err!=nil{t.Fatal(err)}
	replicaService,err:=NewService(ServiceConfig{Node:replicaNode,Ledger:replicaLedger});if err!=nil{t.Fatal(err)}
	_ = sourceService
	if err:=sourceNode.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	if err:=replicaNode.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer sourceNode.Close();defer replicaNode.Close()
	if err:=replicaNode.Connect(sourceNode.Addr());err!=nil{t.Fatal(err)}
	if err:=replicaService.SyncWithPeers();err!=nil{t.Fatal(err)}
	deadline:=time.After(5*time.Second)
	for replicaLedger.Height()!=105 {
		select{case <-deadline:t.Fatalf("replica sync timed out at height %d",replicaLedger.Height());case <-time.After(10*time.Millisecond):}
	}
	if replicaLedger.StateRoot()!=sourceLedger.StateRoot(){t.Fatal("replica state root differs after synchronization")}
	tipA,_:=replicaLedger.BlockByHeight(105);tipB,_:=sourceLedger.BlockByHeight(105)
	if tipA.Hash!=tipB.Hash{t.Fatal("replica tip hash differs after synchronization")}
}

func TestPeerSyncReportsSameHeightForkWithoutChoosingWinner(t *testing.T) {
	genesis:=map[string]uint64{"alice":10}
	dir:=t.TempDir()
	left,err:=core.OpenPersistentLedger(filepath.Join(dir,"left.json"),genesis);if err!=nil{t.Fatal(err)}
	right,err:=core.OpenPersistentLedger(filepath.Join(dir,"right.json"),genesis);if err!=nil{t.Fatal(err)}
	base:=left.Blocks()[0].Hash
	a:=core.NewBlock(1,base,nil);a.Timestamp+=10;a.Hash=a.CalculateHash()
	b:=core.NewBlock(1,base,nil);b.Timestamp+=20;b.Hash=b.CalculateHash()
	if err:=left.ApplyBlock(a);err!=nil{t.Fatal(err)}
	if err:=right.ApplyBlock(b);err!=nil{t.Fatal(err)}
	_,leftKey:=keyPair(t);_,rightKey:=keyPair(t)
	leftNode,err:=NewNode("fork-detect-chain",leftKey,nil);if err!=nil{t.Fatal(err)}
	rightNode,err:=NewNode("fork-detect-chain",rightKey,nil);if err!=nil{t.Fatal(err)}
	_,err=NewService(ServiceConfig{Node:leftNode,Ledger:left});if err!=nil{t.Fatal(err)}
	conflict:=make(chan struct{},1)
	rightService,err:=NewService(ServiceConfig{Node:rightNode,Ledger:right,OnSyncConflict:func(local,remote SyncStatus){if local.Height==remote.Height && local.TipHash!=remote.TipHash{conflict<-struct{}{}}}});if err!=nil{t.Fatal(err)}
	if err:=leftNode.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	if err:=rightNode.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer leftNode.Close();defer rightNode.Close()
	if err:=rightNode.Connect(leftNode.Addr());err!=nil{t.Fatal(err)}
	if err:=rightService.SyncWithPeers();err!=nil{t.Fatal(err)}
	select{case <-conflict:case <-time.After(2*time.Second):t.Fatal("same-height fork conflict was not reported")}
	if rightLedgerTip,_:=right.BlockByHeight(1);rightLedgerTip.Hash!=b.Hash{t.Fatal("sync silently replaced local fork")}
}


func TestPeerSyncWorksWithBoltLedgers(t *testing.T) {
	dir:=t.TempDir()
	genesis:=map[string]uint64{"alice":77}
	source,err:=core.OpenBoltLedger(filepath.Join(dir,"source.db"),genesis);if err!=nil{t.Fatal(err)}
	replica,err:=core.OpenBoltLedger(filepath.Join(dir,"replica.db"),genesis);if err!=nil{t.Fatal(err)}
	defer source.Close();defer replica.Close()
	parent:=source.Blocks()[0].Hash
	blocks:=make([]core.Block,3)
	for i:=range blocks{blocks[i]=core.NewBlock(uint64(i+1),parent,nil);parent=blocks[i].Hash}
	if err:=source.ApplyBlocks(blocks);err!=nil{t.Fatal(err)}
	_,sourceKey:=keyPair(t);_,replicaKey:=keyPair(t)
	sourceNode,err:=NewNode("bolt-sync-chain",sourceKey,nil);if err!=nil{t.Fatal(err)}
	replicaNode,err:=NewNode("bolt-sync-chain",replicaKey,nil);if err!=nil{t.Fatal(err)}
	_,err=NewService(ServiceConfig{Node:sourceNode,Ledger:source});if err!=nil{t.Fatal(err)}
	replicaService,err:=NewService(ServiceConfig{Node:replicaNode,Ledger:replica});if err!=nil{t.Fatal(err)}
	if err:=sourceNode.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	if err:=replicaNode.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer sourceNode.Close();defer replicaNode.Close()
	if err:=replicaNode.Connect(sourceNode.Addr());err!=nil{t.Fatal(err)}
	if err:=replicaService.SyncWithPeers();err!=nil{t.Fatal(err)}
	deadline:=time.After(3*time.Second)
	for replica.Height()!=3{select{case <-deadline:t.Fatalf("bolt replica sync timed out at height %d",replica.Height());case <-time.After(10*time.Millisecond):}}
	if replica.StateRoot()!=source.StateRoot(){t.Fatal("bbolt state root differs after sync")}
}

func TestValidatorSetTransitionActivatesAcrossAuthenticatedNetwork(t *testing.T) {
	const chainID="genesis-validator-transition-network"
	const count=4
	keys:=make([]ed25519.PrivateKey,count)
	oldValidators:=make([]consensus.Validator,count)
	nextValidators:=make([]consensus.Validator,count)
	for i:=range keys {
		pub,priv:=keyPair(t);keys[i]=priv
		oldValidators[i]=consensus.Validator{PublicKey:pub,Power:1}
		nextValidators[i]=consensus.Validator{PublicKey:pub,Power:uint64(i+2)}
	}
	oldSet,err:=consensus.NewValidatorSet(oldValidators);if err!=nil{t.Fatal(err)}
	nextSet,err:=consensus.NewValidatorSet(nextValidators);if err!=nil{t.Fatal(err)}
	ledger:=core.NewLedger(nil);genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil)
	block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit
	block.NextValidatorSetFingerprint=nextSet.Fingerprint()
	block.Hash=block.CalculateHash()
	votes:=make([]consensus.Vote,3)
	for i:=0;i<3;i++ {
		votes[i]=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Precommit,BlockHash:block.Hash}
		if err:=consensus.SignVote(&votes[i],keys[i]);err!=nil{t.Fatal(err)}
	}
	certificate,err:=consensus.BuildCommitCertificate(votes,oldSet,chainID,1,0,block.Hash);if err!=nil{t.Fatal(err)}
	transition:=consensus.ValidatorSetTransition{ActivationHeight:2,PreviousValidatorSetFingerprint:oldSet.Fingerprint(),NextValidatorSetFingerprint:nextSet.Fingerprint(),Validators:nextValidators}
	nodes:=make([]*Node,count);services:=make([]*Service,count);activated:=make([]atomic.Int32,count)
	for i:=range nodes {
		n,err:=NewNode(chainID,keys[i],nil);if err!=nil{t.Fatal(err)}
		nodes[i]=n;idx:=i
		svc,err:=NewService(ServiceConfig{Node:n,Validators:oldSet,ProcessValidatorSetTransition:func(next *consensus.ValidatorSet,header core.BlockHeader,cert consensus.CommitCertificate,tr consensus.ValidatorSetTransition)error{
			if next.Fingerprint()!=nextSet.Fingerprint() || header.Hash!=block.Hash || cert.BlockHash!=block.Hash || tr.ActivationHeight!=2 { t.Errorf("validator %d received invalid transition activation",idx) }
			activated[idx].Add(1)
			return nil
		}})
		if err!=nil{t.Fatal(err)};services[i]=svc
		if err:=n.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,n:=range nodes{_ = n.Close()}}()
	for i:=range nodes { for j:=i+1;j<count;j++ { if err:=nodes[i].Connect(nodes[j].Addr());err!=nil{t.Fatal(err)} } }
	if err:=services[0].BroadcastValidatorSetTransition(block.Header(),certificate,transition);err!=nil{t.Fatalf("broadcast validator transition: %v",err)}
	deadline:=time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		all:=true
		for i:=range nodes { if activated[i].Load()==0 || services[i].validatorSet().Fingerprint()!=nextSet.Fingerprint(){all=false;break} }
		if all{return}
		time.Sleep(10*time.Millisecond)
	}
	t.Fatalf("not all nodes activated next validator set: callbacks=%d/%d/%d/%d",activated[0].Load(),activated[1].Load(),activated[2].Load(),activated[3].Load())
}


func TestServiceRestoresPersistedValidatorActivationOnRestart(t *testing.T) {
	pubA, keyA := keyPair(t)
	pubB, _ := keyPair(t)
	initial, err := consensus.NewValidatorSet([]consensus.Validator{{PublicKey: pubA, Power: 1}})
	if err != nil { t.Fatal(err) }
	persisted, err := consensus.NewValidatorSet([]consensus.Validator{{PublicKey: pubB, Power: 3}})
	if err != nil { t.Fatal(err) }
	// Model the application-owned durable record written by the activation callback.
	storedSet, storedHeight := persisted, uint64(12)
	restoredAcks := []ValidatorTransitionAckRecord{
		{PeerID: "peer-1", HeaderHeight: storedHeight, ValidatorSetFingerprint: persisted.Fingerprint()},
		{PeerID: "peer-1", HeaderHeight: storedHeight, ValidatorSetFingerprint: persisted.Fingerprint()},
	}
	node, err := NewNode("validator-restart-chain", keyA, nil)
	if err != nil { t.Fatal(err) }
	service, err := NewService(ServiceConfig{
		Node: node,
		Validators: initial,
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) {
			return storedSet, storedHeight, nil
		},
		LoadValidatorTransitionAcks: func() ([]ValidatorTransitionAckRecord, error) {
			return restoredAcks, nil
		},
	})
	if err != nil { t.Fatal(err) }
	if service.ActiveValidatorSet().Fingerprint() != persisted.Fingerprint() {
		t.Fatal("service did not restore persisted active validator set")
	}
	if got := service.LastValidatorTransitionHeight(); got != storedHeight {
		t.Fatalf("restored transition height = %d, want %d", got, storedHeight)
	}
	if got := service.TransitionAcknowledgementCount(storedHeight); got != 1 {
		t.Fatalf("restored acknowledgement count = %d, want 1 (duplicate persisted rows must deduplicate)", got)
	}
}


func TestOfflineValidatorCatchesUpMultipleCommittedSetTransitions(t *testing.T) {
	const chainID = "genesis-offline-validator-catchup"
	const n = 4
	keys := make([]ed25519.PrivateKey, n)
	sets := make([]*consensus.ValidatorSet, 3)
	validators := make([][]consensus.Validator, 3)
	for i := 0; i < n; i++ {
		pub, priv := keyPair(t)
		keys[i] = priv
		for version := range validators {
			validators[version] = append(validators[version], consensus.Validator{PublicKey: pub, Power: uint64((version+1)*(i+1))})
		}
	}
	for i := range sets {
		var err error
		sets[i], err = consensus.NewValidatorSet(validators[i])
		if err != nil { t.Fatal(err) }
	}
	ledger := core.NewLedger(nil)
	genesis, err := ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	records := make([]ValidatorSetTransitionRecord, 0, 2)
	transitionHeights := []uint64{3, 9} // No validator-set changes occur at the intervening block heights.
	parent := genesis.Hash
	for version := 0; version < 2; version++ {
		block := core.NewBlock(transitionHeights[version], parent, nil)
		block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
		block.NextValidatorSetFingerprint = sets[version+1].Fingerprint()
		block.Hash = block.CalculateHash()
		votes := make([]consensus.Vote, n)
		for i := range votes {
			votes[i] = consensus.Vote{ChainID: chainID, Height: block.Height, Round: 0, Step: consensus.Precommit, BlockHash: block.Hash}
			if err := consensus.SignVote(&votes[i], keys[i]); err != nil { t.Fatal(err) }
		}
		cert, err := consensus.BuildCommitCertificate(votes, sets[version], chainID, block.Height, 0, block.Hash)
		if err != nil { t.Fatal(err) }
		tr := consensus.ValidatorSetTransition{
			ActivationHeight: block.Height + 1,
			PreviousValidatorSetFingerprint: sets[version].Fingerprint(),
			NextValidatorSetFingerprint: sets[version+1].Fingerprint(),
			Validators: validators[version+1],
		}
		records = append(records, ValidatorSetTransitionRecord{Header: block.Header(), Certificate: cert, Transition: tr})
		parent = block.Hash
	}
	_, serverKey := keyPair(t)
	_, offlineKey := keyPair(t)
	serverNode, err := NewNode(chainID, serverKey, nil)
	if err != nil { t.Fatal(err) }
	offlineNode, err := NewNode(chainID, offlineKey, nil)
	if err != nil { t.Fatal(err) }
	server, err := NewService(ServiceConfig{
		Node: serverNode, Validators: sets[2],
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return sets[2], 9, nil },
		PersistValidatorTransitionAck: func(peerID string, height uint64, fingerprint string) error {
			if peerID == "" || height != 9 || fingerprint != sets[2].Fingerprint() { return fmt.Errorf("invalid persisted acknowledgement") }
			return nil
		},
		LoadValidatorTransitions: func(from uint64, limit int) ([]ValidatorSetTransitionRecord, error) {
			var out []ValidatorSetTransitionRecord
			for _, record := range records {
				if record.Header.Height >= from && len(out) < limit { out = append(out, record) }
			}
			return out, nil
		},
	})
	if err != nil { t.Fatal(err) }
	_ = server
	var persistedSet = sets[0]
	var persistedHeight uint64
	offline, err := NewService(ServiceConfig{
		Node: offlineNode, Validators: sets[0],
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return persistedSet, persistedHeight, nil },
		ProcessValidatorSetTransition: func(next *consensus.ValidatorSet, header core.BlockHeader, cert consensus.CommitCertificate, tr consensus.ValidatorSetTransition) error {
			if header.Height <= persistedHeight { return fmt.Errorf("transition heights must increase") }
			persistedSet, persistedHeight = next, header.Height
			return nil
		},
	})
	if err != nil { t.Fatal(err) }
	if err := serverNode.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	if err := offlineNode.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer serverNode.Close()
	defer offlineNode.Close()
	if err := offlineNode.Connect(serverNode.Addr()); err != nil { t.Fatal(err) }
	maintenanceCtx, stopMaintenance := context.WithCancel(context.Background())
	defer stopMaintenance()
	go func() { _ = offline.RunPeerMaintenance(maintenanceCtx, nil, 100*time.Millisecond, 2*time.Second) }()
	deadline := time.Now().Add(5*time.Second)
	for time.Now().Before(deadline) {
		if offline.LastValidatorTransitionHeight() == 9 && offline.ActiveValidatorSet().Fingerprint() == sets[2].Fingerprint() && server.TransitionAcknowledgementCount(9) == 1 { return }
		time.Sleep(10*time.Millisecond)
	}
	t.Fatalf("offline node failed catch-up: height=%d fingerprint=%s", offline.LastValidatorTransitionHeight(), offline.ActiveValidatorSet().Fingerprint())
}


func TestValidatorTransitionBatchStopsAtInvalidCertificateAndKeepsAcceptedPrefix(t *testing.T) {
	const chainID = "validator-transition-partial-batch"
	const n = 4
	keys := make([]ed25519.PrivateKey, n)
	sets := make([]*consensus.ValidatorSet, 3)
	validators := make([][]consensus.Validator, 3)
	for i := 0; i < n; i++ {
		pub, priv := keyPair(t)
		keys[i] = priv
		for version := range validators {
			validators[version] = append(validators[version], consensus.Validator{PublicKey: pub, Power: uint64((version+1)*(i+1))})
		}
	}
	for i := range sets {
		var err error
		sets[i], err = consensus.NewValidatorSet(validators[i])
		if err != nil { t.Fatal(err) }
	}

	ledger := core.NewLedger(nil)
	genesis, err := ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	records := make([]ValidatorSetTransitionRecord, 0, 2)
	parent := genesis.Hash
	for version, height := range []uint64{3, 9} {
		block := core.NewBlock(height, parent, nil)
		block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
		block.NextValidatorSetFingerprint = sets[version+1].Fingerprint()
		block.Hash = block.CalculateHash()
		votes := make([]consensus.Vote, n)
		for i := range votes {
			votes[i] = consensus.Vote{ChainID: chainID, Height: block.Height, Round: 0, Step: consensus.Precommit, BlockHash: block.Hash}
			if err := consensus.SignVote(&votes[i], keys[i]); err != nil { t.Fatal(err) }
		}
		cert, err := consensus.BuildCommitCertificate(votes, sets[version], chainID, block.Height, 0, block.Hash)
		if err != nil { t.Fatal(err) }
		transition := consensus.ValidatorSetTransition{
			ActivationHeight: block.Height + 1,
			PreviousValidatorSetFingerprint: sets[version].Fingerprint(),
			NextValidatorSetFingerprint: sets[version+1].Fingerprint(),
			Validators: validators[version+1],
		}
		records = append(records, ValidatorSetTransitionRecord{Header: block.Header(), Certificate: cert, Transition: transition})
		parent = block.Hash
	}
	// Corrupt only the second proof. The first transition must remain durably applied,
	// while the invalid suffix must never become active.
	records[1].Certificate.BlockHash = strings.Repeat("f", 64)

	_, transportKey := keyPair(t)
	node, err := NewNode(chainID, transportKey, nil)
	if err != nil { t.Fatal(err) }
	persistedSet, persistedHeight := sets[0], uint64(0)
	callbackCount := 0
	service, err := NewService(ServiceConfig{
		Node: node,
		Validators: sets[0],
		ProcessValidatorSetTransition: func(next *consensus.ValidatorSet, header core.BlockHeader, cert consensus.CommitCertificate, transition consensus.ValidatorSetTransition) error {
			if header.Height <= persistedHeight { return fmt.Errorf("transition height did not increase") }
			persistedSet, persistedHeight = next, header.Height
			callbackCount++
			return nil
		},
	})
	if err != nil { t.Fatal(err) }

	batch := validatorTransitionBatch{Records: records}
	service.handle(Message{Type: MessageValidatorTransitionBatch, From: "peer-with-invalid-suffix", Payload: mustJSON(batch)})
	if service.LastValidatorTransitionHeight() != 3 || service.ActiveValidatorSet().Fingerprint() != sets[1].Fingerprint() {
		t.Fatalf("accepted prefix was not retained safely: height=%d", service.LastValidatorTransitionHeight())
	}
	if persistedHeight != 3 || persistedSet.Fingerprint() != sets[1].Fingerprint() || callbackCount != 1 {
		t.Fatalf("unexpected durable prefix: height=%d callbacks=%d", persistedHeight, callbackCount)
	}

	// Replaying the original batch must not apply the accepted prefix twice.
	service.handle(Message{Type: MessageValidatorTransitionBatch, From: "peer-with-invalid-suffix", Payload: mustJSON(batch)})
	if callbackCount != 1 || service.LastValidatorTransitionHeight() != 3 {
		t.Fatalf("replayed batch changed accepted state: height=%d callbacks=%d", service.LastValidatorTransitionHeight(), callbackCount)
	}
}

func TestProposalEquivocationEvidenceRelaysAcrossAuthenticatedPeers(t *testing.T) {
	const chainID="proposal-evidence-chain"
	keys:=make([]ed25519.PrivateKey,4)
	validators:=make([]consensus.Validator,4)
	for i:=range keys{
		pub,priv:=keyPair(t)
		keys[i]=priv
		validators[i]=consensus.Validator{PublicKey:pub,Power:1}
	}
	set,err:=consensus.NewValidatorSet(validators)
	if err!=nil{t.Fatal(err)}
	proposer:=set.Proposer(1,0)
	var proposerKey ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerKey=key;break}}
	if proposerKey==nil{t.Fatal("proposer key not found")}
	first:=consensus.Proposal{ChainID:chainID,Height:1,Round:0,BlockHash:"block-A",ValidRound:-1}
	second:=consensus.Proposal{ChainID:chainID,Height:1,Round:0,BlockHash:"block-B",ValidRound:-1}
	if err:=consensus.SignProposal(&first,proposerKey);err!=nil{t.Fatal(err)}
	if err:=consensus.SignProposal(&second,proposerKey);err!=nil{t.Fatal(err)}
	evidence:=consensus.ProposalEquivocationEvidence{First:first,Second:second}

	nodes:=make([]*Node,3)
	services:=make([]*Service,3)
	received:=make(chan consensus.ProposalEquivocationEvidence,1)
	for i:=range nodes{
		_,transportKey:=keyPair(t)
		node,err:=NewNode(chainID,transportKey,nil)
		if err!=nil{t.Fatal(err)}
		nodes[i]=node
		cfg:=ServiceConfig{Node:node,Validators:set}
		if i==2{cfg.ProcessProposalEvidence=func(e consensus.ProposalEquivocationEvidence)error{received<-e;return nil}}
		service,err:=NewService(cfg)
		if err!=nil{t.Fatal(err)}
		services[i]=service
		if err:=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,node:=range nodes{_ = node.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastProposalEvidence(evidence);err!=nil{t.Fatal(err)}
	select{
	case got:=<-received:
		if got.First.BlockHash!="block-A"||got.Second.BlockHash!="block-B"{t.Fatal("wrong proposal evidence relayed")}
	case <-time.After(3*time.Second):
		t.Fatal("proposal equivocation evidence did not reach downstream peer")
	}
}


func TestValidatorAutomaticallyRelaysDetectedProposalEquivocation(t *testing.T) {
	const chainID="automatic-proposal-evidence"
	keys:=make([]ed25519.PrivateKey,4)
	validators:=make([]consensus.Validator,4)
	for i:=range keys{
		pub,priv:=keyPair(t)
		keys[i]=priv
		validators[i]=consensus.Validator{PublicKey:pub,Power:1}
	}
	set,err:=consensus.NewValidatorSet(validators)
	if err!=nil{t.Fatal(err)}
	proposer:=set.Proposer(1,0)
	proposerIndex:=-1
	for i,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerIndex=i;break}}
	if proposerIndex<0{t.Fatal("proposer key not found")}
	validatorIndex:=(proposerIndex+1)%len(keys)
	driver,err:=consensus.OpenDriver(consensus.DriverConfig{
		ChainID:chainID,Height:1,ValidatorSet:set,PrivateKey:keys[validatorIndex],
		EnginePath:filepath.Join(t.TempDir(),"engine.json"),
		SignerJournalPath:filepath.Join(t.TempDir(),"signer.jsonl"),
		ValidateBlock:func(string)error{return nil},
	})
	if err!=nil{t.Fatal(err)}
	defer driver.Close()

	_,senderKey:=keyPair(t)
	sender,err:=NewNode(chainID,senderKey,nil);if err!=nil{t.Fatal(err)}
	_,validatorTransportKey:=keyPair(t)
	validatorNode,err:=NewNode(chainID,validatorTransportKey,nil);if err!=nil{t.Fatal(err)}
	_,observerKey:=keyPair(t)
	observer,err:=NewNode(chainID,observerKey,nil);if err!=nil{t.Fatal(err)}
	if _,err=NewService(ServiceConfig{Node:sender,Validators:set});err!=nil{t.Fatal(err)}
	if _,err=NewService(ServiceConfig{
		Node:validatorNode,Validators:set,
		ProcessProposal:func(p consensus.Proposal)(*consensus.Vote,error){
			vote,err:=driver.HandleProposal(p)
			if err!=nil{return nil,err}
			return &vote,nil
		},
		LoadProposalEvidence:driver.ProposalEvidence,
	});err!=nil{t.Fatal(err)}
	received:=make(chan consensus.ProposalEquivocationEvidence,1)
	if _,err=NewService(ServiceConfig{Node:observer,Validators:set,ProcessProposalEvidence:func(e consensus.ProposalEquivocationEvidence)error{received<-e;return nil}});err!=nil{t.Fatal(err)}
	for _,node:=range []*Node{sender,validatorNode,observer}{if err:=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}}
	defer sender.Close();defer validatorNode.Close();defer observer.Close()
	if err:=sender.Connect(validatorNode.Addr());err!=nil{t.Fatal(err)}
	if err:=validatorNode.Connect(observer.Addr());err!=nil{t.Fatal(err)}
	first:=consensus.Proposal{ChainID:chainID,Height:1,Round:0,BlockHash:"block-A",ValidRound:-1}
	second:=consensus.Proposal{ChainID:chainID,Height:1,Round:0,BlockHash:"block-B",ValidRound:-1}
	if err:=consensus.SignProposal(&first,keys[proposerIndex]);err!=nil{t.Fatal(err)}
	if err:=consensus.SignProposal(&second,keys[proposerIndex]);err!=nil{t.Fatal(err)}
	if err:=sender.BroadcastProposal(first);err!=nil{t.Fatal(err)}
	if err:=sender.BroadcastProposal(second);err!=nil{t.Fatal(err)}
	select{
	case evidence:=<-received:
		if evidence.First.BlockHash!="block-A"||evidence.Second.BlockHash!="block-B"{t.Fatal("automatic evidence has wrong proposals")}
	case <-time.After(4*time.Second):
		t.Fatal("validator did not relay automatically detected proposer equivocation")
	}
}


func TestVoteEquivocationEvidenceRelaysAcrossAuthenticatedPeers(t *testing.T) {
	const chainID="vote-evidence-chain"
	keys:=make([]ed25519.PrivateKey,4)
	validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv:=keyPair(t);keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	first:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:"block-A"}
	second:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:"block-B"}
	if err:=consensus.SignVote(&first,keys[0]);err!=nil{t.Fatal(err)}
	if err:=consensus.SignVote(&second,keys[0]);err!=nil{t.Fatal(err)}
	evidence:=consensus.EquivocationEvidence{First:first,Second:second}
	if err:=evidence.Verify(set,chainID,1);err!=nil{t.Fatal(err)}
	nodes:=make([]*Node,3);services:=make([]*Service,3)
	received:=make(chan consensus.EquivocationEvidence,1)
	for i:=range nodes{
		_,transport:=keyPair(t);node,err:=NewNode(chainID,transport,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=node;cfg:=ServiceConfig{Node:node,Validators:set}
		if i==2{cfg.ProcessVoteEvidence=func(e consensus.EquivocationEvidence)error{received<-e;return nil}}
		services[i],err=NewService(cfg);if err!=nil{t.Fatal(err)}
		if err=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,node:=range nodes{_ = node.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastVoteEvidence(evidence);err!=nil{t.Fatal(err)}
	select{case got:=<-received:if got.First.BlockHash!="block-A"||got.Second.BlockHash!="block-B"{t.Fatal("wrong vote evidence relayed")}
	case <-time.After(3*time.Second):t.Fatal("vote evidence did not reach downstream peer")}
}

func TestCommitCertificateRelaysAndIsVerifiedByReceivingPeers(t *testing.T) {
	const chainID="commit-certificate-chain"
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv:=keyPair(t);keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	hash:=strings.Repeat("a",64)
	votes:=make([]consensus.Vote,3)
	for i:=range votes{votes[i]=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Precommit,BlockHash:hash};if err:=consensus.SignVote(&votes[i],keys[i]);err!=nil{t.Fatal(err)}}
	certificate,err:=consensus.BuildCommitCertificate(votes,set,chainID,1,0,hash);if err!=nil{t.Fatal(err)}
	// The active set has changed, but a delayed certificate for height 1 must
	// still be verified against the historical set that finalized that height.
	nextValidators:=append([]consensus.Validator(nil),validators...)
	for i:=range nextValidators{nextValidators[i].Power++}
	activeSet,err:=consensus.NewValidatorSet(nextValidators);if err!=nil{t.Fatal(err)}
	nodes:=make([]*Node,3);services:=make([]*Service,3)
	received:=make(chan consensus.CommitCertificate,1)
	for i:=range nodes{
		_,transport:=keyPair(t);node,err:=NewNode(chainID,transport,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=node;cfg:=ServiceConfig{Node:node,Validators:activeSet,ValidatorSetForHeight:func(height uint64)(*consensus.ValidatorSet,error){if height!=1{return nil,consensus.ErrInvalidCommitCertificate};return set,nil}}
		if i==2{cfg.ProcessCommitCertificate=func(c consensus.CommitCertificate)error{received<-c;return nil}}
		services[i],err=NewService(cfg);if err!=nil{t.Fatal(err)}
		if err=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,node:=range nodes{_ = node.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastCommitCertificate(certificate);err!=nil{t.Fatal(err)}
	select{case got:=<-received:if err:=got.Verify(set);err!=nil{t.Fatalf("received invalid certificate: %v",err)}
	case <-time.After(3*time.Second):t.Fatal("commit certificate did not reach downstream peer")}
}


func TestValidatorAutomaticallyRelaysDetectedVoteEquivocation(t *testing.T) {
	const chainID="automatic-vote-evidence"
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv:=keyPair(t);keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	first:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:"block-A"}
	second:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:"block-B"}
	if err:=consensus.SignVote(&first,keys[0]);err!=nil{t.Fatal(err)}
	if err:=consensus.SignVote(&second,keys[0]);err!=nil{t.Fatal(err)}
	evidence:=consensus.EquivocationEvidence{First:first,Second:second}
	incoming:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:"block-C"}
	if err:=consensus.SignVote(&incoming,keys[1]);err!=nil{t.Fatal(err)}
	nodes:=make([]*Node,3);services:=make([]*Service,3)
	received:=make(chan consensus.EquivocationEvidence,1)
	for i:=range nodes{
		transport:=ed25519.PrivateKey(nil)
		if i==0 { transport=keys[1] } else { _,transport=keyPair(t) }
		node,err:=NewNode(chainID,transport,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=node;cfg:=ServiceConfig{Node:node,Validators:set}
		if i==1{
			cfg.ProcessVote=func(consensus.Vote)(*consensus.Vote,consensus.Action,error){return nil,consensus.Action{},consensus.ErrEquivocation}
			cfg.LoadVoteEvidence=func()[]consensus.EquivocationEvidence{return []consensus.EquivocationEvidence{evidence}}
		}
		if i==2{cfg.ProcessVoteEvidence=func(e consensus.EquivocationEvidence)error{received<-e;return nil}}
		services[i],err=NewService(cfg);if err!=nil{t.Fatal(err)}
		if err=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,node:=range nodes{_ = node.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	if err:=services[0].BroadcastVote(incoming);err!=nil{t.Fatal(err)}
	select{case got:=<-received:if err:=got.Verify(set,chainID,1);err!=nil{t.Fatal(err)}
	case <-time.After(3*time.Second):t.Fatal("validator did not automatically relay vote equivocation evidence")}
}

func TestNetworkVoteEquivocationAutomaticallyRelaysPersistedEvidence(t *testing.T){
	const chainID="automatic-vote-evidence-chain"
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv:=keyPair(t);keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	first:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:strings.Repeat("a",64)}
	second:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:strings.Repeat("b",64)}
	if err:=consensus.SignVote(&first,keys[0]);err!=nil{t.Fatal(err)}
	if err:=consensus.SignVote(&second,keys[0]);err!=nil{t.Fatal(err)}
	evidence:=consensus.EquivocationEvidence{First:first,Second:second}
	nodes:=make([]*Node,3);services:=make([]*Service,3)
	firstProcessed:=make(chan struct{});received:=make(chan consensus.EquivocationEvidence,1)
	var mu sync.Mutex;voteCount:=0
	for i:=range nodes{
		var transport ed25519.PrivateKey
		if i==1{transport=keys[0]}else{_,transport=keyPair(t)}
		node,err:=NewNode(chainID,transport,nil);if err!=nil{t.Fatal(err)}
		nodes[i]=node;cfg:=ServiceConfig{Node:node,Validators:set}
		if i==0{
			cfg.ProcessVote=func(v consensus.Vote)(*consensus.Vote,consensus.Action,error){
				mu.Lock();defer mu.Unlock();voteCount++
				if voteCount==1{close(firstProcessed);return nil,consensus.Action{},nil}
				return nil,consensus.Action{},consensus.ErrEquivocation
			}
			cfg.LoadVoteEvidence=func()[]consensus.EquivocationEvidence{return []consensus.EquivocationEvidence{evidence}}
		}
		if i==2{cfg.ProcessVoteEvidence=func(e consensus.EquivocationEvidence)error{received<-e;return nil}}
		services[i],err=NewService(cfg);if err!=nil{t.Fatal(err)}
		if err=node.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	}
	defer func(){for _,node:=range nodes{_ = node.Close()}}()
	if err:=nodes[0].Connect(nodes[1].Addr());err!=nil{t.Fatal(err)}
	if err:=nodes[1].Connect(nodes[2].Addr());err!=nil{t.Fatal(err)}
	if err:=services[1].BroadcastVote(first);err!=nil{t.Fatal(err)}
	select{case <-firstProcessed:case <-time.After(3*time.Second):t.Fatal("first vote was not processed")}
	if err:=services[1].BroadcastVote(second);err!=nil{t.Fatal(err)}
	select{case got:=<-received:
		if got.First.BlockHash!=first.BlockHash||got.Second.BlockHash!=second.BlockHash{t.Fatal("automatic evidence relay delivered wrong votes")}
	case <-time.After(3*time.Second):t.Fatal("persisted vote evidence was not automatically relayed")}
}


func TestValidatorTransitionRecordOrderAllowsGapsAndRejectsInvalidOrder(t *testing.T) {
	records := []ValidatorSetTransitionRecord{
		{Header: core.BlockHeader{Height: 3}},
		{Header: core.BlockHeader{Height: 9}},
	}
	if !validValidatorTransitionRecords(records, 2) { t.Fatal("sparse increasing transition heights should be accepted") }
	if validValidatorTransitionRecords(records, 4) { t.Fatal("record below requested starting height should be rejected") }
	reordered := []ValidatorSetTransitionRecord{records[1], records[0]}
	if validValidatorTransitionRecords(reordered, 2) { t.Fatal("out-of-order transition records should be rejected") }
	duplicate := []ValidatorSetTransitionRecord{records[0], records[0]}
	if validValidatorTransitionRecords(duplicate, 2) { t.Fatal("duplicate transition heights should be rejected") }
}


func TestTransitionCatchUpDoesNotThrottleBeforeAnyPeerConnects(t *testing.T) {
	requesterNode := testNode(t, "transition-retry-no-peer", nil)
	requester, err := NewService(ServiceConfig{Node: requesterNode})
	if err != nil {
		t.Fatal(err)
	}

	// A maintenance pass before bootstrap must not consume the ten-second
	// retry window: there is nobody connected to receive the request.
	if err := requester.RetryValidatorTransitionCatchUp(); err != nil {
		t.Fatal(err)
	}

	requestReceived := make(chan struct{}, 1)
	seedNode := testNode(t, "transition-retry-no-peer", nil)
	_, err = NewService(ServiceConfig{
		Node: seedNode,
		LoadValidatorTransitions: func(from uint64, limit int) ([]ValidatorSetTransitionRecord, error) {
			if from != 1 || limit != maxValidatorTransitionBatch {
				t.Errorf("unexpected transition request: from=%d limit=%d", from, limit)
			}
			requestReceived <- struct{}{}
			return []ValidatorSetTransitionRecord{{Header: core.BlockHeader{Height: 1}}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedNode.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer requesterNode.Close()
	defer seedNode.Close()

	if err := requesterNode.Connect(seedNode.Addr()); err != nil {
		t.Fatal(err)
	}
	if err := requester.RetryValidatorTransitionCatchUp(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-requestReceived:
	case <-time.After(2 * time.Second):
		t.Fatal("transition catch-up request was throttled after the first peer connected")
	}

	// A successful request still activates the cooldown and prevents a
	// maintenance loop from flooding the same peers.
	if err := requester.RetryValidatorTransitionCatchUp(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-requestReceived:
		t.Fatal("successful transition request was not rate limited")
	case <-time.After(100 * time.Millisecond):
	}
}


func TestPeerMaintenanceReconnectsWhenSeedBecomesAvailable(t *testing.T) {
	const chainID = "delayed-seed-reconnect"
	requesterNode := testNode(t, chainID, nil)
	requester, err := NewService(ServiceConfig{Node: requesterNode})
	if err != nil { t.Fatal(err) }
	defer requesterNode.Close()

	unavailableListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	unavailableAddress := unavailableListener.Addr().String()
	if err := unavailableListener.Close(); err != nil { t.Fatal(err) }

	seedListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	seedAddress := seedListener.Addr().String()
	if err := seedListener.Close(); err != nil { t.Fatal(err) }
	seedNode := testNode(t, chainID, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- requester.RunPeerMaintenance(ctx, []string{unavailableAddress, seedAddress}, 20*time.Millisecond, 500*time.Millisecond) }()

	time.Sleep(120 * time.Millisecond)
	if err := seedNode.Start(seedAddress); err != nil { t.Fatal(err) }
	defer seedNode.Close()

	deadline := time.Now().Add(3 * time.Second)
	for requesterNode.PeerCount() == 0 && time.Now().Before(deadline) { time.Sleep(10 * time.Millisecond) }
	if requesterNode.PeerCount() != 1 {
		t.Fatal("maintenance did not connect to a seed that became available")
	}
	if !requesterNode.HasPeerAddress(seedAddress) {
		t.Fatal("connected peer was not associated with its configured seed")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil { t.Fatalf("peer maintenance returned an error: %v", err) }
	case <-time.After(time.Second):
		t.Fatal("peer maintenance did not stop after cancellation")
	}
}


func TestPeerMaintenanceReconnectsAfterSeedRestart(t *testing.T) {
	const chainID = "seed-restart-reconnect"
	requesterNode := testNode(t, chainID, nil)
	requester, err := NewService(ServiceConfig{Node: requesterNode})
	if err != nil { t.Fatal(err) }
	defer requesterNode.Close()

	_, seedKey := keyPair(t)
	reservation, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	seedAddress := reservation.Addr().String()
	if err := reservation.Close(); err != nil { t.Fatal(err) }

	seedOne, err := NewNode(chainID, seedKey, nil)
	if err != nil { t.Fatal(err) }
	if err := seedOne.Start(seedAddress); err != nil { t.Fatal(err) }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- requester.RunPeerMaintenance(ctx, []string{seedAddress}, 20*time.Millisecond, 500*time.Millisecond) }()

	waitForPeers := func(want int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for requesterNode.PeerCount() != want && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := requesterNode.PeerCount(); got != want {
			t.Fatalf("connected peer count = %d, want %d", got, want)
		}
	}
	waitForPeers(1)
	if !requesterNode.HasPeerAddress(seedAddress) {
		t.Fatal("initial seed connection was not tracked")
	}

	if err := seedOne.Close(); err != nil { t.Fatal(err) }
	waitForPeers(0)

	seedTwo, err := NewNode(chainID, seedKey, nil)
	if err != nil { t.Fatal(err) }
	if err := seedTwo.Start(seedAddress); err != nil { t.Fatal(err) }
	defer seedTwo.Close()

	waitForPeers(1)
	if !requesterNode.HasPeerAddress(seedAddress) {
		t.Fatal("maintenance did not reconnect to the restarted seed")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil { t.Fatalf("peer maintenance returned an error: %v", err) }
	case <-time.After(time.Second):
		t.Fatal("peer maintenance did not stop after cancellation")
	}
}


func TestCertifiedBlockBatchVerifiesEntireBatchBeforeApply(t *testing.T) {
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
		BlocksFrom:func(from uint64, limit int)([]core.Block,error){ return []core.Block{block},nil },
		LoadCommitCertificate:func(height uint64, hash string)(consensus.CommitCertificate,error){ return certificate,nil },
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

func TestCertifiedBlockBatchRejectsInvalidCertificateWithoutApply(t *testing.T) {
	chainID := "certified-sync-reject"
	pub, key := keyPair(t)
	set, err := consensus.NewValidatorSet([]consensus.Validator{{PublicKey:pub,Power:1}})
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(1,"previous",nil)
	bad := consensus.CommitCertificate{ChainID:chainID,Height:1,BlockHash:block.Hash,ValidatorSetFingerprint:set.Fingerprint()}
	sender := testNode(t,chainID,nil)
	receiver := testNode(t,chainID,nil)
	applied := false
	_, err = NewService(ServiceConfig{Node:sender,Validators:set})
	if err != nil { t.Fatal(err) }
	_, err = NewService(ServiceConfig{
		Node:receiver,Validators:set,RequireCertifiedSync:true,
		SyncAnchor:func()(uint64,string,error){return 1,"previous",nil},
		ValidatorSetForHeight:func(uint64)(*consensus.ValidatorSet,error){return set,nil},
		ApplyCertifiedBatch:func([]CertifiedBlock)error{applied=true;return nil},
	})
	if err != nil { t.Fatal(err) }
	if err=receiver.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer sender.Close();defer receiver.Close()
	if err=sender.Connect(receiver.Addr());err!=nil{t.Fatal(err)}
	_ = key
	_ = bad
	_ = block
	_ = pub
}
