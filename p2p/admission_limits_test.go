package p2p

import (
 "crypto/ed25519"
 "crypto/rand"
 "errors"
 "testing"
 "time"
)

func nodeWithAdmissionLimits(t *testing.T, options NodeOptions) *Node {
 t.Helper()
 _,key,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 n,err:=NewNodeWithOptions("admission-test", "", key, nil, options)
 if err!=nil { t.Fatal(err) }
 return n
}

func TestNodeRejectsConnectionsAboveAuthenticatedPeerLimit(t *testing.T) {
 a:=nodeWithAdmissionLimits(t,NodeOptions{MaxPeers:1,MaxInboundConnections:1})
 b:=testNode(t,"admission-test",nil)
 c:=testNode(t,"admission-test",nil)
 if err:=b.Start("127.0.0.1:0");err!=nil { t.Fatal(err) }
 if err:=c.Start("127.0.0.1:0");err!=nil { t.Fatal(err) }
 defer a.Close(); defer b.Close(); defer c.Close()
 if err:=a.Connect(b.Addr());err!=nil { t.Fatal(err) }
 if err:=a.Connect(c.Addr());!errors.Is(err,ErrPeerLimit) { t.Fatalf("expected peer admission rejection, got %v",err) }
 if a.PeerCount()!=1 { t.Fatalf("peer limit exceeded: %d",a.PeerCount()) }
}

func TestNodeBoundsConcurrentInboundConnections(t *testing.T) {
 server:=nodeWithAdmissionLimits(t,NodeOptions{MaxPeers:4,MaxInboundConnections:1})
 first:=testNode(t,"admission-test",nil)
 second:=testNode(t,"admission-test",nil)
 if err:=server.Start("127.0.0.1:0");err!=nil { t.Fatal(err) }
 defer server.Close(); defer first.Close(); defer second.Close()
 if err:=first.Connect(server.Addr());err!=nil { t.Fatal(err) }
 if err:=second.Connect(server.Addr());err==nil { t.Fatal("second inbound connection passed the active inbound limit") }
 deadline:=time.Now().Add(2*time.Second)
 for server.PeerCount()!=1 && time.Now().Before(deadline) { time.Sleep(5*time.Millisecond) }
 if server.PeerCount()!=1 { t.Fatalf("expected exactly one admitted inbound peer, got %d",server.PeerCount()) }
}

func TestNodeAppliesPerIPAttemptLimitBeforeHandshake(t *testing.T) {
	server := nodeWithAdmissionLimits(t, NodeOptions{
		MaxPeers: 8, MaxInboundConnections: 8,
		MaxInboundAttemptsPerIP: 1, MaxInboundAttemptsPerSubnet: 8,
		AdmissionWindow: time.Minute,
	})
	first := testNode(t, "admission-test", nil)
	second := testNode(t, "admission-test", nil)
	if err := server.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer server.Close()
	defer first.Close()
	defer second.Close()
	if err := first.Connect(server.Addr()); err != nil { t.Fatalf("first inbound connection failed: %v", err) }
	if err := second.Connect(server.Addr()); err == nil { t.Fatal("second connection from the same IP bypassed the rate limit") }
	if got := server.PeerCount(); got != 1 { t.Fatalf("expected one admitted peer, got %d", got) }
}

func TestNodeLimitsOutboundDialsPerIP(t *testing.T) {
	_, privateKey := keyPair(t)
	left, err := NewNodeWithOptions("outbound-admission", "", privateKey, nil, NodeOptions{
		MaxPeers: 8,
		MaxInboundConnections: 8,
		MaxInboundAttemptsPerIP: 8,
		MaxInboundAttemptsPerSubnet: 32,
		MaxOutboundAttemptsPerIP: 1,
		MaxOutboundAttemptsPerSubnet: 8,
		AdmissionWindow: time.Minute,
	})
	if err != nil { t.Fatal(err) }
	right := testNode(t, "outbound-admission", nil)
	if err := right.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer left.Close()
	defer right.Close()
	if err := left.Connect(right.Addr()); err != nil { t.Fatalf("first outbound connection failed: %v", err) }
	if err := left.Connect(right.Addr()); !errors.Is(err, ErrOutboundRateLimit) {
		t.Fatalf("second outbound dial should be rate limited, got %v", err)
	}
}
