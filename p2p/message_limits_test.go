package p2p

import (
	"errors"
	"testing"
	"time"
)

func TestMessageLimiterEnforcesPeerAndGlobalBudgets(t *testing.T) {
	start := time.Unix(100, 0)
	limiter, err := NewMessageLimiter(MessageRateLimits{PerPeer: 2, Global: 3, Window: time.Second})
	if err != nil { t.Fatal(err) }
	if !limiter.Allow("peer-a", start) || !limiter.Allow("peer-a", start) {
		t.Fatal("messages inside configured peer budget were rejected")
	}
	if limiter.Allow("peer-a", start) { t.Fatal("per-peer message budget was exceeded") }
	if !limiter.Allow("peer-b", start) { t.Fatal("second peer should have remaining global budget") }
	if limiter.Allow("peer-c", start) { t.Fatal("global message budget was exceeded") }
	if !limiter.Allow("peer-a", start.Add(time.Second)) { t.Fatal("peer budget did not reset after window") }
}

func TestMessageLimiterRemovesDisconnectedPeerState(t *testing.T) {
	limiter, err := NewMessageLimiter(MessageRateLimits{PerPeer: 1, Global: 2, Window: time.Second})
	if err != nil { t.Fatal(err) }
	now := time.Now()
	if !limiter.Allow("peer-a", now) { t.Fatal("first message rejected") }
	limiter.RemovePeer("peer-a")
	if len(limiter.peers) != 0 { t.Fatal("disconnected peer rate state was retained") }
	if !limiter.Allow("peer-a", now) { t.Fatal("reconnected peer did not receive a fresh peer budget") }
}

func TestMessageTypeAllowlistRejectsUnknownTypes(t *testing.T) {
	for _, kind := range []string{"hello", "admin_command", "arbitrary-json", ""} {
		if allowedMessageType(kind) { t.Fatalf("unexpected message type allowed: %q", kind) }
	}
	for _, kind := range []string{MessageTransaction, MessageBlock, MessageVote, MessageProposal, MessageTimeout,
		MessageBlockRequest, MessageBlockBatch, MessageSyncStatusRequest, MessageSyncStatus,
		MessageTimeoutEvidence, MessageProposalEvidence, MessageVoteEvidence, MessageCommitCertificate,
		MessageValidatorSetTransition, MessageValidatorTransitionRequest, MessageValidatorTransitionBatch,
		MessageValidatorTransitionAck, "genesis_ping", "genesis_pong"} {
		if !allowedMessageType(kind) { t.Fatalf("protocol message type missing from allowlist: %q", kind) }
	}
}

func TestBroadcastRejectsUnknownMessageType(t *testing.T) {
	node := testNode(t, "message-allowlist", nil)
	defer node.Close()
	if err := node.Broadcast("admin_command", map[string]int{"x": 1}); !errors.Is(err, ErrUnknownMessageType) {
		t.Fatalf("expected unknown message rejection, got %v", err)
	}
}

func TestNodeDisconnectsPeerExceedingMessageBudget(t *testing.T) {
	_, receiverKey := keyPair(t)
	receiver, err := NewNodeWithOptions("message-rate", "", receiverKey, nil, NodeOptions{
		MaxPeers: 8, MaxInboundConnections: 8,
		MaxInboundAttemptsPerIP: 20, MaxInboundAttemptsPerSubnet: 128,
		MaxOutboundAttemptsPerIP: 20, MaxOutboundAttemptsPerSubnet: 128,
		MaxMessagesPerPeer: 1, MaxMessagesGlobal: 10, MessageRateWindow: time.Second,
	})
	if err != nil { t.Fatal(err) }
	sender := testNode(t, "message-rate", nil)
	if err := receiver.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer receiver.Close()
	defer sender.Close()
	if err := sender.Connect(receiver.Addr()); err != nil { t.Fatal(err) }
	if err := sender.Broadcast("ping", map[string]int{"n": 1}); err != nil { t.Fatal(err) }
	if err := sender.Broadcast("ping", map[string]int{"n": 2}); err != nil { t.Fatal(err) }
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (sender.PeerCount() != 0 || receiver.PeerCount() != 0) {
		time.Sleep(5 * time.Millisecond)
	}
	if sender.PeerCount() != 0 || receiver.PeerCount() != 0 {
		t.Fatalf("rate-limited peer remained connected: sender=%d receiver=%d", sender.PeerCount(), receiver.PeerCount())
	}
}
