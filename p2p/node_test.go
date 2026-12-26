package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"bufio"
	"encoding/json"
	"strings"
	"errors"
	"sync"
	"testing"
	"time"
)

func testNode(t *testing.T,chain string,handler Handler)*Node{
	t.Helper()
	_,key,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	n,err:=NewNode(chain,key,handler);if err!=nil{t.Fatal(err)}
	return n
}

func TestTwoNodesHandshakeAndBroadcast(t *testing.T){
	received:=make(chan Message,1)
	a:=testNode(t,"genesis-test",nil)
	b:=testNode(t,"genesis-test",func(m Message){received<-m})
	if err:=b.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer a.Close();defer b.Close()
	if err:=a.Connect(b.Addr());err!=nil{t.Fatal(err)}
	if a.PeerCount()!=1{t.Fatalf("expected one connected peer, got %d",a.PeerCount())}
	if err:=a.Broadcast("transaction",map[string]any{"nonce":1});err!=nil{t.Fatal(err)}
	select{
	case m:=<-received:
		if m.Type!="transaction"||m.ChainID!="genesis-test"||m.From!=a.ID(){t.Fatalf("unexpected message: %+v",m)}
		var payload map[string]any
		if err:=json.Unmarshal(m.Payload,&payload);err!=nil||payload["nonce"]!=float64(1){t.Fatalf("bad payload: %s",m.Payload)}
	case <-time.After(2*time.Second):t.Fatal("message was not delivered")
	}
}

func TestDifferentChainCannotConnect(t *testing.T){
	a:=testNode(t,"chain-a",nil);b:=testNode(t,"chain-b",nil)
	if err:=b.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer a.Close();defer b.Close()
	if err:=a.Connect(b.Addr());err==nil{t.Fatal("expected chain mismatch rejection")}
}

func TestSignedMessageTamperingRejected(t *testing.T){
	n:=testNode(t,"genesis-test",nil)
	m,err:=n.signMessage("vote",map[string]string{"hash":"one"});if err!=nil{t.Fatal(err)}
	m.Payload=json.RawMessage(`{"hash":"two"}`)
	if !errors.Is(verifyMessage(m),ErrInvalidMessage){t.Fatal("tampered payload passed signature verification")}
}

func TestPeerCanSendConcurrentMessages(t *testing.T){
	var mu sync.Mutex
	count:=0
	got:=make(chan struct{},20)
	a:=testNode(t,"genesis-test",nil)
	b:=testNode(t,"genesis-test",func(Message){mu.Lock();count++;mu.Unlock();got<-struct{}{}})
	if err:=b.Start("127.0.0.1:0");err!=nil{t.Fatal(err)}
	defer a.Close();defer b.Close()
	if err:=a.Connect(b.Addr());err!=nil{t.Fatal(err)}
	var wg sync.WaitGroup
	for i:=0;i<20;i++{wg.Add(1);go func(i int){defer wg.Done();if err:=a.Broadcast("ping",map[string]int{"n":i});err!=nil{t.Error(err)}}(i)}
	wg.Wait()
	for i:=0;i<20;i++{select{case <-got:case <-time.After(2*time.Second):t.Fatal("concurrent message missing")}}
	mu.Lock();defer mu.Unlock();if count!=20{t.Fatalf("expected 20 messages, got %d",count)}
}

func TestFrameSizeLimit(t *testing.T){
	_,err:=readMessage(bufio.NewReader(strings.NewReader(strings.Repeat("x",maxFrameBytes+1)+"\n")))
	if !errors.Is(err,ErrInvalidMessage){t.Fatalf("expected frame limit error, got %v",err)}
}

func TestClosedNodeCannotRestartOrConnect(t *testing.T) {
	n:=testNode(t,"closed-chain",nil)
	if err:=n.Close();err!=nil{t.Fatal(err)}
	if err:=n.Start("127.0.0.1:0");err==nil{t.Fatal("closed node unexpectedly restarted")}
	if err:=n.Connect("127.0.0.1:1");err==nil{t.Fatal("closed node unexpectedly connected")}
}

 
func TestPeerHandshakeRejectsDifferentGenesisFingerprint(t *testing.T) {
	_, keyA := keyPair(t)
	_, keyB := keyPair(t)
	a, err := NewNodeWithGenesis("shared-chain", strings.Repeat("a", 64), keyA, nil)
	if err != nil { t.Fatal(err) }
	b, err := NewNodeWithGenesis("shared-chain", strings.Repeat("b", 64), keyB, nil)
	if err != nil { t.Fatal(err) }
	if err := b.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer a.Close()
	defer b.Close()
	if err := a.Connect(b.Addr()); err != ErrGenesisMismatch {
		t.Fatalf("expected genesis mismatch, got %v", err)
	}
	if a.PeerCount() != 0 || b.PeerCount() != 0 { t.Fatal("genesis-mismatched peers remained connected") }
}

func TestPeerHandshakeAcceptsMatchingGenesisFingerprint(t *testing.T) {
	_, keyA := keyPair(t)
	_, keyB := keyPair(t)
	fingerprint := strings.Repeat("c", 64)
	a, err := NewNodeWithGenesis("shared-chain", fingerprint, keyA, nil)
	if err != nil { t.Fatal(err) }
	b, err := NewNodeWithGenesis("shared-chain", fingerprint, keyB, nil)
	if err != nil { t.Fatal(err) }
	if err := b.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer a.Close()
	defer b.Close()
	if err := a.Connect(b.Addr()); err != nil { t.Fatal(err) }
	deadline:=time.Now().Add(5*time.Second)
	for (a.PeerCount()!=1 || b.PeerCount()!=1) && time.Now().Before(deadline) { time.Sleep(10*time.Millisecond) }
	if a.PeerCount() != 1 || b.PeerCount() != 1 { t.Fatalf("matching genesis peers did not connect: a=%d b=%d",a.PeerCount(),b.PeerCount()) }
}


func TestNodeTracksAuthenticatedOutboundSeedAddress(t *testing.T) {
	a := testNode(t, "seed-address", nil)
	b := testNode(t, "seed-address", nil)
	if err := b.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer a.Close()
	defer b.Close()
	if a.HasPeerAddress(b.Addr()) { t.Fatal("unconnected seed reported as connected") }
	if err := a.Connect(b.Addr()); err != nil { t.Fatal(err) }
	if !a.HasPeerAddress(b.Addr()) { t.Fatal("authenticated outbound seed address was not tracked") }
	if a.HasPeerAddress("127.0.0.1:1") { t.Fatal("unrelated address reported as connected") }
}
