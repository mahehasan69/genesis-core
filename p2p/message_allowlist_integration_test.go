package p2p

import (
	"testing"
	"time"
)

func TestAuthenticatedPeerCannotInjectUnknownMessageType(t *testing.T) {
	received := make(chan Message, 1)
	sender := testNode(t, "unknown-message-chain", nil)
	receiver := testNode(t, "unknown-message-chain", func(message Message) { received <- message })
	if err := receiver.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	defer sender.Close()
	defer receiver.Close()
	if err := sender.Connect(receiver.Addr()); err != nil { t.Fatal(err) }

	message, err := sender.signMessage("admin_command", map[string]string{"action":"override"})
	if err != nil { t.Fatal(err) }
	sender.mu.RLock()
	peer := sender.peers[receiver.ID()]
	sender.mu.RUnlock()
	if peer == nil { t.Fatal("authenticated peer not registered") }
	if err := writeMessage(peer, message); err != nil { t.Fatal(err) }

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (sender.PeerCount() != 0 || receiver.PeerCount() != 0) {
		time.Sleep(5 * time.Millisecond)
	}
	if sender.PeerCount() != 0 || receiver.PeerCount() != 0 {
		t.Fatalf("unknown message type did not disconnect peer: sender=%d receiver=%d", sender.PeerCount(), receiver.PeerCount())
	}
	select {
	case message := <-received:
		t.Fatalf("unknown message reached application handler: %+v", message)
	default:
	}
}
