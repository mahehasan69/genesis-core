package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"testing"
	"time"
)

type fixedTLSState struct { state tls.ConnectionState }
func (f fixedTLSState) ConnectionState() tls.ConnectionState { return f.state }

func TestNodeTLSCertificateVerifiesAndMatchesPeerID(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	certificate, err := makeNodeTLSCertificate(privateKey)
	if err != nil { t.Fatal(err) }
	if err := verifyNodeCertificate(certificate.Certificate); err != nil { t.Fatalf("valid node certificate rejected: %v", err) }
	state := tls.ConnectionState{Version: tls.VersionTLS13, PeerCertificates: []*x509.Certificate{certificate.Leaf}}
	if err := verifyTLSPeerIdentity(fixedTLSState{state}, encodeNodeID(publicKey)); err != nil { t.Fatalf("matching certificate identity rejected: %v", err) }
	if err := verifyTLSPeerIdentity(fixedTLSState{state}, "wrong-peer-id"); err == nil { t.Fatal("mismatched peer ID accepted") }
}

func TestNodeTLSRejectsNonTLS13AndInvalidCertificates(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	node, err := NewNode("tls-config", privateKey, nil)
	if err != nil { t.Fatal(err) }
	defer node.Close()
	server := node.serverTLSConfig()
	client := node.clientTLSConfig()
	if server.MinVersion != tls.VersionTLS13 || server.MaxVersion != tls.VersionTLS13 { t.Fatal("server TLS version is not pinned to TLS 1.3") }
	if client.MinVersion != tls.VersionTLS13 || client.MaxVersion != tls.VersionTLS13 { t.Fatal("client TLS version is not pinned to TLS 1.3") }
	if server.ClientAuth != tls.RequireAnyClientCert { t.Fatal("server does not require a client certificate") }
	if err := verifyNodeCertificate(nil); err == nil { t.Fatal("empty certificate chain accepted") }
	if err := verifyNodeCertificate([][]byte{{1,2,3}}); err == nil { t.Fatal("malformed certificate accepted") }
}

func TestPeerConnectionsNegotiateTLS13(t *testing.T) {
	left := testNode(t, "tls-integration", nil)
	right := testNode(t, "tls-integration", nil)
	if err := right.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer left.Close()
	defer right.Close()
	if err := left.Connect(right.Addr()); err != nil { t.Fatal(err) }
	deadline := time.Now().Add(3*time.Second)
	for (left.PeerCount()!=1 || right.PeerCount()!=1) && time.Now().Before(deadline) { time.Sleep(5*time.Millisecond) }
	if left.PeerCount()!=1 || right.PeerCount()!=1 { t.Fatalf("peer handshake did not complete: left=%d right=%d",left.PeerCount(),right.PeerCount()) }
	left.mu.RLock()
	outbound := left.peers[right.ID()]
	left.mu.RUnlock()
	right.mu.RLock()
	inbound := right.peers[left.ID()]
	right.mu.RUnlock()
	for name, p := range map[string]*peer{"outbound":outbound,"inbound":inbound} {
		if p == nil { t.Fatalf("%s peer missing",name) }
		conn, ok := p.conn.(*tls.Conn)
		if !ok { t.Fatalf("%s connection is not TLS",name) }
		if state:=conn.ConnectionState(); state.Version!=tls.VersionTLS13 { t.Fatalf("%s negotiated TLS version %#x",name,state.Version) }
		if err:=verifyTLSPeerIdentity(conn,p.id); err!=nil { t.Fatalf("%s peer identity mismatch: %v",name,err) }
	}
}
