package p2p

import (
	"bufio"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

const (
	protocolVersion = "genesis-p2p-v0.8"
	maxFrameBytes = 1 << 20
	MessageTransaction = "transaction"
	MessageBlock = "block"
	MessageVote = "consensus_vote"
	MessageProposal = "consensus_proposal"
	MessageTimeout = "consensus_timeout"
)

var (
	ErrInvalidMessage = errors.New("invalid p2p message")
	ErrChainMismatch = errors.New("peer belongs to a different chain")
	ErrPeerExists = errors.New("peer is already connected")
	ErrGenesisMismatch = errors.New("peer belongs to a different genesis configuration")
	ErrPeerLimit = errors.New("peer admission limit reached")
	ErrOutboundRateLimit = errors.New("outbound peer dial rate limit reached")
	ErrMessageRateLimit = errors.New("peer message rate limit reached")
	ErrUnknownMessageType = errors.New("unsupported p2p message type")
)

type Message struct {
	Type string `json:"type"`
	ChainID string `json:"chain_id"`
	From string `json:"from"`
	Payload json.RawMessage `json:"payload"`
	Signature []byte `json:"signature"`
}

type peer struct {
	conn net.Conn
	writer *bufio.Writer
	mu sync.Mutex
	id string
	remoteAddress string
	lastSeen time.Time
}

type Handler func(Message)

type helloPayload struct {
	Version string `json:"version"`
	GenesisHash string `json:"genesis_hash"`
}

// NodeOptions bounds authenticated peers and concurrent inbound handshakes.
type NodeOptions struct {
 MaxPeers int
 MaxInboundConnections int
 MaxInboundAttemptsPerIP int
 MaxInboundAttemptsPerSubnet int
 AdmissionWindow time.Duration
 MaxTrackedAdmissionSources int
 MaxOutboundAttemptsPerIP int
 MaxOutboundAttemptsPerSubnet int
 MaxMessagesPerPeer int
 MaxMessagesGlobal int
 MessageRateWindow time.Duration
}
func DefaultNodeOptions() NodeOptions {
 return NodeOptions{
  MaxPeers:64, MaxInboundConnections:32,
  MaxInboundAttemptsPerIP:20, MaxInboundAttemptsPerSubnet:128,
  AdmissionWindow:time.Minute, MaxTrackedAdmissionSources:8192,
  MaxOutboundAttemptsPerIP:20, MaxOutboundAttemptsPerSubnet:128,
  MaxMessagesPerPeer:120, MaxMessagesGlobal:2000, MessageRateWindow:time.Second,
 }
}

type Node struct {
	chainID string
	genesisHash string
	privateKey ed25519.PrivateKey
	publicKey ed25519.PublicKey
	tlsCertificate tls.Certificate
	listener net.Listener
	lifecycleMu sync.Mutex
	handler Handler
	mu sync.RWMutex
	peers map[string]*peer
	maxPeers int
	inboundSlots chan struct{}
	admission *AdmissionLimiter
	outboundAdmission *AdmissionLimiter
	messageLimiter *MessageLimiter
	closeOnce sync.Once
	closed chan struct{}
	wg sync.WaitGroup
}

func NewNode(chainID string, privateKey ed25519.PrivateKey, handler Handler) (*Node,error) {
	return NewNodeWithGenesis(chainID, "", privateKey, handler)
}

// NewNodeWithGenesis binds the authenticated peer handshake to a canonical
// genesis fingerprint as well as the chain identifier.
func NewNodeWithGenesis(chainID, genesisHash string, privateKey ed25519.PrivateKey, handler Handler) (*Node,error) {
 return NewNodeWithOptions(chainID, genesisHash, privateKey, handler, NodeOptions{})
}

// NewNodeWithOptions creates a node with explicit connection-admission limits.
func NewNodeWithOptions(chainID, genesisHash string, privateKey ed25519.PrivateKey, handler Handler, options NodeOptions) (*Node,error) {
	if chainID=="" || len(privateKey)!=ed25519.PrivateKeySize { return nil,ErrInvalidMessage }
 defaults := DefaultNodeOptions()
 if options.MaxPeers <= 0 { options.MaxPeers = defaults.MaxPeers }
 if options.MaxInboundConnections <= 0 { options.MaxInboundConnections = defaults.MaxInboundConnections }
 if options.MaxInboundConnections > options.MaxPeers { options.MaxInboundConnections = options.MaxPeers }
 if options.MaxInboundAttemptsPerIP <= 0 { options.MaxInboundAttemptsPerIP = defaults.MaxInboundAttemptsPerIP }
 if options.MaxInboundAttemptsPerSubnet <= 0 { options.MaxInboundAttemptsPerSubnet = defaults.MaxInboundAttemptsPerSubnet }
 if options.AdmissionWindow <= 0 { options.AdmissionWindow = defaults.AdmissionWindow }
 if options.MaxTrackedAdmissionSources <= 0 { options.MaxTrackedAdmissionSources = defaults.MaxTrackedAdmissionSources }
 admission, err := NewAdmissionLimiter(AdmissionLimits{
  PerIP:options.MaxInboundAttemptsPerIP,
  PerSubnet:options.MaxInboundAttemptsPerSubnet,
  Window:options.AdmissionWindow,
  MaxTrackedSources:options.MaxTrackedAdmissionSources,
 })
 if err != nil { return nil, err }
 if options.MaxOutboundAttemptsPerIP <= 0 { options.MaxOutboundAttemptsPerIP = defaults.MaxOutboundAttemptsPerIP }
 if options.MaxOutboundAttemptsPerSubnet <= 0 { options.MaxOutboundAttemptsPerSubnet = defaults.MaxOutboundAttemptsPerSubnet }
 outboundAdmission, err := NewAdmissionLimiter(AdmissionLimits{
  PerIP:options.MaxOutboundAttemptsPerIP,
  PerSubnet:options.MaxOutboundAttemptsPerSubnet,
  Window:options.AdmissionWindow,
  MaxTrackedSources:options.MaxTrackedAdmissionSources,
 })
 if err != nil { return nil, err }
 if options.MaxMessagesPerPeer <= 0 { options.MaxMessagesPerPeer = defaults.MaxMessagesPerPeer }
 if options.MaxMessagesGlobal <= 0 { options.MaxMessagesGlobal = defaults.MaxMessagesGlobal }
 if options.MessageRateWindow <= 0 { options.MessageRateWindow = defaults.MessageRateWindow }
 messageLimiter, err := NewMessageLimiter(MessageRateLimits{PerPeer:options.MaxMessagesPerPeer, Global:options.MaxMessagesGlobal, Window:options.MessageRateWindow})
 if err != nil { return nil, err }
	if genesisHash != "" {
		raw, err := hex.DecodeString(genesisHash)
		if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != genesisHash { return nil,ErrInvalidMessage }
	}
	pub:=append(ed25519.PublicKey(nil),privateKey.Public().(ed25519.PublicKey)...)
	certificate, certErr := makeNodeTLSCertificate(privateKey)
	if certErr != nil { return nil, certErr }
	return &Node{chainID:chainID,genesisHash:genesisHash,privateKey:append(ed25519.PrivateKey(nil),privateKey...),publicKey:pub,tlsCertificate:certificate,handler:handler,peers:make(map[string]*peer),maxPeers:options.MaxPeers,inboundSlots:make(chan struct{},options.MaxInboundConnections),admission:admission,outboundAdmission:outboundAdmission,messageLimiter:messageLimiter,closed:make(chan struct{})},nil
}

func (n *Node) ID() string { return hex.EncodeToString(n.publicKey) }

func (n *Node) Start(address string) error {
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()
	select {case <-n.closed:return errors.New("node is closed");default:}
	if n.listener!=nil { return errors.New("node already started") }
	ln,err:=net.Listen("tcp",address); if err!=nil { return err }
	n.listener=tls.NewListener(ln,n.serverTLSConfig())
	n.wg.Add(1)
	go n.acceptLoop()
	return nil
}

func (n *Node) Addr() string {
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()
	if n.listener==nil { return "" }
	return n.listener.Addr().String()
}

func messageBytes(m Message) []byte {
	out:=[]byte("GENESIS-P2P-MESSAGE-v0.8")
	var size [4]byte
	binary.BigEndian.PutUint32(size[:],uint32(len(m.Type))); out=append(out,size[:]...); out=append(out,m.Type...)
	binary.BigEndian.PutUint32(size[:],uint32(len(m.ChainID))); out=append(out,size[:]...); out=append(out,m.ChainID...)
	binary.BigEndian.PutUint32(size[:],uint32(len(m.From))); out=append(out,size[:]...); out=append(out,m.From...)
	binary.BigEndian.PutUint32(size[:],uint32(len(m.Payload))); out=append(out,size[:]...); out=append(out,m.Payload...)
	return out
}

func (n *Node) signMessage(kind string,payload any) (Message,error) {
	raw,err:=json.Marshal(payload); if err!=nil { return Message{},err }
	m:=Message{Type:kind,ChainID:n.chainID,From:n.ID(),Payload:raw}
	m.Signature=ed25519.Sign(n.privateKey,messageBytes(m))
	return m,nil
}

func verifyMessage(m Message) error {
	pubBytes,err:=hex.DecodeString(m.From)
	if err!=nil || len(pubBytes)!=ed25519.PublicKeySize || m.Type=="" || m.ChainID=="" || len(m.Payload)>maxFrameBytes || len(m.Signature)!=ed25519.SignatureSize {
		return ErrInvalidMessage
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes),messageBytes(m),m.Signature) { return ErrInvalidMessage }
	return nil
}

func writeMessage(p *peer,m Message) error {
	data,err:=json.Marshal(m); if err!=nil { return err }
	if len(data)>maxFrameBytes { return ErrInvalidMessage }
	p.mu.Lock(); defer p.mu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(5*time.Second))
	defer p.conn.SetWriteDeadline(time.Time{})
	if _,err=p.writer.Write(data);err!=nil{return err}
	if err=p.writer.WriteByte('\n');err!=nil{return err}
	return p.writer.Flush()
}

func readMessage(r *bufio.Reader) (Message,error) {
	line:=make([]byte,0,4096)
	for {
		part,err:=r.ReadSlice('\n')
		if len(line)+len(part)>maxFrameBytes { return Message{},ErrInvalidMessage }
		line=append(line,part...)
		if err==nil { break }
		if !errors.Is(err,bufio.ErrBufferFull) { return Message{},err }
	}
	var m Message
	if err:=json.Unmarshal(line,&m);err!=nil{return Message{},ErrInvalidMessage}
	if err:=verifyMessage(m);err!=nil{return Message{},err}
	return m,nil
}

func (n *Node) hello() (Message,error) {
	return n.signMessage("hello", helloPayload{Version:protocolVersion, GenesisHash:n.genesisHash})
}

func (n *Node) acceptLoop() {
	defer n.wg.Done()
	for {
		conn,err:=n.listener.Accept()
		if err!=nil {
			select {case <-n.closed:return;default:}
			continue
		}
        if n.admission == nil || !n.admission.Allow(conn.RemoteAddr().String()) {
            _ = conn.Close()
            continue
        }
        select {
        case n.inboundSlots <- struct{}{}:
            n.wg.Add(1)
            go n.handleInbound(conn)
        default:
            _ = conn.Close()
        }
	}
}

func (n *Node) handleInbound(conn net.Conn) {
	defer n.wg.Done()
    defer func(){ <-n.inboundSlots }()
	_ = conn.SetDeadline(time.Now().Add(5*time.Second))
	tlsConn, ok := conn.(*tls.Conn)
	if !ok || tlsConn.Handshake() != nil { _ = conn.Close(); return }
	r:=bufio.NewReaderSize(conn,4096)
	msg,err:=readMessage(r)
	if err!=nil || msg.Type!="hello" { conn.Close();return }
	if msg.ChainID!=n.chainID || verifyTLSPeerIdentity(tlsConn,msg.From)!=nil { conn.Close();return }
	var remoteHello helloPayload
	if json.Unmarshal(msg.Payload,&remoteHello)!=nil || remoteHello.Version!=protocolVersion { conn.Close();return }
	p:=&peer{conn:conn,writer:bufio.NewWriter(conn),id:msg.From,remoteAddress:conn.RemoteAddr().String(),lastSeen:time.Now()}
	localHello, helloErr := n.hello()
	if helloErr != nil || writeMessage(p,localHello) != nil { conn.Close();return }
	// Reply with our fingerprint before closing so the dialer can report the
	// precise genesis mismatch instead of a generic EOF.
	if remoteHello.GenesisHash != n.genesisHash { conn.Close();return }
	if err=n.register(p);err!=nil {conn.Close();return}
	_ = conn.SetDeadline(time.Time{})
	n.readLoop(p,r)
}

func (n *Node) Connect(address string) error {
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()
	select {case <-n.closed:return errors.New("node is closed");default:}
	resolved, resolveErr := net.ResolveTCPAddr("tcp", address)
	if resolveErr != nil || resolved == nil || resolved.IP == nil || resolved.Port <= 0 {
		if resolveErr != nil { return resolveErr }
		return ErrInvalidRemoteAddress
	}
	if n.outboundAdmission == nil || !n.outboundAdmission.Allow(resolved.String()) {
		return ErrOutboundRateLimit
	}
	dialer := &net.Dialer{Timeout:5*time.Second}
	conn,err:=tls.DialWithDialer(dialer,"tcp",resolved.String(),n.clientTLSConfig());if err!=nil{return err}
	_ = conn.SetDeadline(time.Now().Add(5*time.Second))
	p:=&peer{conn:conn,writer:bufio.NewWriter(conn),remoteAddress:address}
	hello,err:=n.hello();if err!=nil{conn.Close();return err}
	if err=writeMessage(p,hello);err!=nil{conn.Close();return err}
	r:=bufio.NewReaderSize(conn,4096)
	response,err:=readMessage(r)
	if err!=nil || response.Type!="hello" {conn.Close();if err!=nil{return err};return ErrInvalidMessage}
	if response.ChainID!=n.chainID {conn.Close();return ErrChainMismatch}
	if verifyTLSPeerIdentity(conn,response.From)!=nil { conn.Close(); return ErrInvalidMessage }
	var remoteHello helloPayload
	if json.Unmarshal(response.Payload,&remoteHello)!=nil || remoteHello.Version!=protocolVersion {conn.Close();return ErrInvalidMessage}
	if remoteHello.GenesisHash != n.genesisHash {conn.Close();return ErrGenesisMismatch}
	p.id=response.From
	p.lastSeen=time.Now()
	if err=n.register(p);err!=nil{conn.Close();return err}
	_ = conn.SetDeadline(time.Time{})
	n.wg.Add(1)
	go func(){defer n.wg.Done();n.readLoop(p,r)}()
	return nil
}

func (n *Node) register(p *peer) error {
	n.mu.Lock();defer n.mu.Unlock()
	if p.id=="" || p.id==n.ID() {return ErrInvalidMessage}
	if _,ok:=n.peers[p.id];ok{return ErrPeerExists}
    if len(n.peers) >= n.maxPeers { return ErrPeerLimit }
	n.peers[p.id]=p
	return nil
}

func (n *Node) remove(p *peer) {
	n.mu.Lock()
	if n.peers[p.id]==p {
		delete(n.peers,p.id)
		if n.messageLimiter != nil { n.messageLimiter.RemovePeer(p.id) }
	}
	n.mu.Unlock()
	_ = p.conn.Close()
}

func (n *Node) readLoop(p *peer,r *bufio.Reader) {
	defer n.remove(p)
	for {
		_ = p.conn.SetReadDeadline(time.Now().Add(90*time.Second))
		msg,err:=readMessage(r)
		if err!=nil {return}
		if msg.ChainID!=n.chainID || msg.From!=p.id || msg.Type=="hello" {return}
		if !allowedMessageType(msg.Type) { return }
		if n.messageLimiter == nil || !n.messageLimiter.Allow(p.id, time.Now()) { return }
		n.mu.Lock()
		if n.peers[p.id]==p {p.lastSeen=time.Now()}
		n.mu.Unlock()
		switch msg.Type {
		case "genesis_ping":
			response,err:=n.signMessage("genesis_pong",map[string]int64{"at":time.Now().UnixNano()})
			if err!=nil || writeMessage(p,response)!=nil {return}
			continue
		case "genesis_pong":
			continue
		}
		if n.handler!=nil {n.handler(msg)}
	}
}

func (n *Node) Broadcast(kind string,payload any) error {
	if !allowedMessageType(kind) {return ErrUnknownMessageType}
	m,err:=n.signMessage(kind,payload);if err!=nil{return err}
	n.mu.RLock()
	peers:=make([]*peer,0,len(n.peers))
	for _,p:=range n.peers {peers=append(peers,p)}
	n.mu.RUnlock()
	var first error
	for _,p:=range peers {if err:=writeMessage(p,m);err!=nil{if first==nil{first=fmt.Errorf("send to peer %s: %w",p.id,err)};n.remove(p)}}
	return first
}

 
// SendToPeer sends one signed application message to a specific authenticated
// peer. The peer ID is the Ed25519 public-key hex from the completed handshake.
func (n *Node) SendToPeer(peerID, kind string, payload any) error {
	if peerID=="" || !allowedMessageType(kind) { return ErrUnknownMessageType }
	m,err:=n.signMessage(kind,payload);if err!=nil{return err}
	n.mu.RLock()
	p:=n.peers[peerID]
	n.mu.RUnlock()
	if p==nil { return fmt.Errorf("peer %s is not connected",peerID) }
	if err=writeMessage(p,m);err!=nil { n.remove(p);return fmt.Errorf("send to peer %s: %w",peerID,err) }
	return nil
}

// Typed broadcast helpers keep the wire message kinds consistent across nodes.
func (n *Node) BroadcastTransaction(tx core.Transaction) error { return n.Broadcast(MessageTransaction,tx) }
func (n *Node) BroadcastBlock(block core.Block) error { return n.Broadcast(MessageBlock,block) }
func (n *Node) BroadcastVote(vote consensus.Vote) error { return n.Broadcast(MessageVote,vote) }
func (n *Node) BroadcastProposal(proposal consensus.Proposal) error { return n.Broadcast(MessageProposal,proposal) }

type PeerStatus struct { ID string; LastSeen time.Time; IdleFor time.Duration }

func (n *Node) PeerCount() int {n.mu.RLock();defer n.mu.RUnlock();return len(n.peers)}

// HasPeerAddress reports whether an authenticated outbound connection to the
// configured seed address is currently registered. It avoids redialing healthy seeds.
func (n *Node) HasPeerAddress(address string) bool {
	if address == "" { return false }
	n.mu.RLock()
	defer n.mu.RUnlock()
	for _, p := range n.peers {
		if p.remoteAddress == address { return true }
	}
	return false
}

func (n *Node) PeerStatuses() []PeerStatus {
	n.mu.RLock()
	defer n.mu.RUnlock()
	now:=time.Now()
	out:=make([]PeerStatus,0,len(n.peers))
	for id,p:=range n.peers {out=append(out,PeerStatus{ID:id,LastSeen:p.lastSeen,IdleFor:now.Sub(p.lastSeen)})}
	return out
}

// PingPeers sends a signed heartbeat directly to each connected peer.
func (n *Node) PingPeers() error {
	n.mu.RLock()
	peers:=make([]*peer,0,len(n.peers))
	for _,p:=range n.peers {peers=append(peers,p)}
	n.mu.RUnlock()
	var first error
	for _,p:=range peers {
		m,err:=n.signMessage("genesis_ping",map[string]int64{"at":time.Now().UnixNano()})
		if err==nil {err=writeMessage(p,m)}
		if err!=nil {if first==nil{first=err};n.remove(p)}
	}
	return first
}

// PruneIdlePeers closes peers that have not produced any authenticated traffic in maxIdle.
func (n *Node) PruneIdlePeers(maxIdle time.Duration) int {
	if maxIdle<=0{return 0}
	n.mu.RLock()
	var stale []*peer
	now:=time.Now()
	for _,p:=range n.peers {if now.Sub(p.lastSeen)>maxIdle{stale=append(stale,p)}}
	n.mu.RUnlock()
	for _,p:=range stale {n.remove(p)}
	return len(stale)
}

func (n *Node) Close() error {
	var closeErr error
	n.closeOnce.Do(func(){
		n.lifecycleMu.Lock()
		defer n.lifecycleMu.Unlock()
		close(n.closed)
		if n.listener!=nil {closeErr=n.listener.Close()}
		n.mu.Lock()
		for id,p:=range n.peers {delete(n.peers,id);_ = p.conn.Close()}
		n.mu.Unlock()
	})
	n.wg.Wait()
	return closeErr
}
