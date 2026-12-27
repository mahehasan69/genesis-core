package p2p

import (
	"errors"
	"sync"
	"time"
)

type MessageRateLimits struct {
	PerPeer int
	Global int
	Window time.Duration
}

type peerMessageWindow struct {
	start time.Time
	count int
}

// MessageLimiter applies bounded fixed-window message budgets. Its peer map
// is bounded by the authenticated peer cap because entries are created only
// for registered peer IDs and removed on disconnect.
type MessageLimiter struct {
	mu sync.Mutex
	limits MessageRateLimits
	globalStart time.Time
	globalCount int
	peers map[string]peerMessageWindow
}

func NewMessageLimiter(limits MessageRateLimits) (*MessageLimiter, error) {
	if limits.PerPeer <= 0 || limits.Global <= 0 || limits.Window <= 0 || limits.PerPeer > limits.Global {
		return nil, errors.New("invalid p2p message rate limits")
	}
	return &MessageLimiter{limits: limits, peers: make(map[string]peerMessageWindow)}, nil
}

func (l *MessageLimiter) Allow(peerID string, now time.Time) bool {
	if peerID == "" { return false }
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.globalStart.IsZero() || now.Sub(l.globalStart) >= l.limits.Window {
		l.globalStart, l.globalCount = now, 0
	}
	window, ok := l.peers[peerID]
	if !ok || now.Sub(window.start) >= l.limits.Window {
		window = peerMessageWindow{start: now}
	}
	if now.Before(window.start) || now.Before(l.globalStart) ||
		window.count >= l.limits.PerPeer || l.globalCount >= l.limits.Global {
		return false
	}
	window.count++
	l.globalCount++
	l.peers[peerID] = window
	return true
}

func (l *MessageLimiter) RemovePeer(peerID string) {
	l.mu.Lock()
	delete(l.peers, peerID)
	l.mu.Unlock()
}

func allowedMessageType(kind string) bool {
	switch kind {
	case MessageTransaction, MessageBlock, MessageCandidateBlock, MessageVote, MessageProposal, MessageTimeout,
		MessageBlockRequest, MessageBlockBatch, MessageSyncStatusRequest, MessageSyncStatus,
		MessageTimeoutEvidence, MessageProposalEvidence, MessageVoteEvidence,
		MessageCommitCertificate, MessageValidatorSetTransition,
		MessageValidatorTransitionRequest, MessageValidatorTransitionBatch,
		MessageValidatorTransitionAck, "genesis_ping", "genesis_pong", "ping":
		return true
	default:
		return false
	}
}
