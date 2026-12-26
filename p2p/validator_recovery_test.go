package p2p

import (
	"crypto/ed25519"
	"fmt"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

func buildValidatorRecoveryFixture(t *testing.T, chainID string) ([]*consensus.ValidatorSet, []ValidatorSetTransitionRecord) {
	t.Helper()
	const validatorCount = 4
	keys := make([]ed25519.PrivateKey, validatorCount)
	sets := make([]*consensus.ValidatorSet, 3)
	validators := make([][]consensus.Validator, 3)
	for i := 0; i < validatorCount; i++ {
		pub, priv := keyPair(t)
		keys[i] = priv
		for version := range validators {
			validators[version] = append(validators[version], consensus.Validator{PublicKey: pub, Power: uint64((version + 1) * (i + 1))})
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
		votes := make([]consensus.Vote, validatorCount)
		for i := range votes {
			votes[i] = consensus.Vote{ChainID: chainID, Height: height, Round: 0, Step: consensus.Precommit, BlockHash: block.Hash}
			if err := consensus.SignVote(&votes[i], keys[i]); err != nil { t.Fatal(err) }
		}
		certificate, err := consensus.BuildCommitCertificate(votes, sets[version], chainID, height, 0, block.Hash)
		if err != nil { t.Fatal(err) }
		transition := consensus.ValidatorSetTransition{
			ActivationHeight: height + 1,
			PreviousValidatorSetFingerprint: sets[version].Fingerprint(),
			NextValidatorSetFingerprint: sets[version+1].Fingerprint(),
			Validators: validators[version+1],
		}
		records = append(records, ValidatorSetTransitionRecord{Header: block.Header(), Certificate: certificate, Transition: transition})
		parent = block.Hash
	}
	return sets, records
}

func waitForRecovery(t *testing.T, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() { return }
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func TestValidatorRecoveryConvergesNodesRestartedAtDifferentTransitionHeights(t *testing.T) {
	const chainID = "validator-recovery-different-heights"
	sets, records := buildValidatorRecoveryFixture(t, chainID)
	_, serverKey := keyPair(t)
	_, earlyKey := keyPair(t)
	_, middleKey := keyPair(t)
	serverNode, err := NewNode(chainID, serverKey, nil)
	if err != nil { t.Fatal(err) }
	earlyNode, err := NewNode(chainID, earlyKey, nil)
	if err != nil { t.Fatal(err) }
	middleNode, err := NewNode(chainID, middleKey, nil)
	if err != nil { t.Fatal(err) }
	defer serverNode.Close()
	defer earlyNode.Close()
	defer middleNode.Close()

	server, err := NewService(ServiceConfig{
		Node: serverNode, Validators: sets[2],
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return sets[2], 9, nil },
		LoadValidatorTransitions: func(from uint64, limit int) ([]ValidatorSetTransitionRecord, error) {
			out := make([]ValidatorSetTransitionRecord, 0, limit)
			for _, record := range records {
				if record.Header.Height >= from && len(out) < limit { out = append(out, record) }
			}
			return out, nil
		},
	})
	if err != nil { t.Fatal(err) }
	_ = server

	newTarget := func(node *Node, initial *consensus.ValidatorSet, height uint64) *Service {
		set, persistedHeight := initial, height
		service, serviceErr := NewService(ServiceConfig{
			Node: node, Validators: initial,
			LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return set, persistedHeight, nil },
			ProcessValidatorSetTransition: func(next *consensus.ValidatorSet, header core.BlockHeader, cert consensus.CommitCertificate, transition consensus.ValidatorSetTransition) error {
				if header.Height <= persistedHeight { return fmt.Errorf("transition height did not increase") }
				set, persistedHeight = next, header.Height
				return nil
			},
		})
		if serviceErr != nil { t.Fatal(serviceErr) }
		return service
	}
	early := newTarget(earlyNode, sets[0], 0)
	middle := newTarget(middleNode, sets[1], 3)
	for _, node := range []*Node{serverNode, earlyNode, middleNode} {
		if err := node.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	}
	if err := earlyNode.Connect(serverNode.Addr()); err != nil { t.Fatal(err) }
	if err := middleNode.Connect(serverNode.Addr()); err != nil { t.Fatal(err) }
	if err := early.RequestValidatorTransitionHistory(serverNode.ID()); err != nil { t.Fatal(err) }
	if err := middle.RequestValidatorTransitionHistory(serverNode.ID()); err != nil { t.Fatal(err) }

	waitForRecovery(t, func() bool {
		return early.LastValidatorTransitionHeight() == 9 &&
			middle.LastValidatorTransitionHeight() == 9 &&
			early.ActiveValidatorSet().Fingerprint() == sets[2].Fingerprint() &&
			middle.ActiveValidatorSet().Fingerprint() == sets[2].Fingerprint() &&
			server.TransitionAcknowledgementCount(9) == 2
	}, "nodes at transition heights 0, 3 and 9 to converge and acknowledge")
}

func TestInterruptedValidatorCatchUpResumesAfterStorageFailureAndRestart(t *testing.T) {
	const chainID = "validator-catchup-storage-restart"
	sets, records := buildValidatorRecoveryFixture(t, chainID)
	_, serverKey := keyPair(t)
	_, clientKey := keyPair(t)
	serverNode, err := NewNode(chainID, serverKey, nil)
	if err != nil { t.Fatal(err) }
	defer serverNode.Close()
	server, err := NewService(ServiceConfig{
		Node: serverNode, Validators: sets[2],
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return sets[2], 9, nil },
		LoadValidatorTransitions: func(from uint64, limit int) ([]ValidatorSetTransitionRecord, error) {
			out := make([]ValidatorSetTransitionRecord, 0, limit)
			for _, record := range records {
				if record.Header.Height >= from && len(out) < limit { out = append(out, record) }
			}
			return out, nil
		},
	})
	if err != nil { t.Fatal(err) }
	_ = server
	if err := serverNode.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }

	persistedSet, persistedHeight := sets[0], uint64(0)
	failSecondTransition := true
	firstNode, err := NewNode(chainID, clientKey, nil)
	if err != nil { t.Fatal(err) }
	firstService, err := NewService(ServiceConfig{
		Node: firstNode, Validators: sets[0],
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return persistedSet, persistedHeight, nil },
		ProcessValidatorSetTransition: func(next *consensus.ValidatorSet, header core.BlockHeader, cert consensus.CommitCertificate, transition consensus.ValidatorSetTransition) error {
			if header.Height == 9 && failSecondTransition { return fmt.Errorf("simulated durable storage failure") }
			persistedSet, persistedHeight = next, header.Height
			return nil
		},
	})
	if err != nil { t.Fatal(err) }
	if err := firstNode.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	if err := firstNode.Connect(serverNode.Addr()); err != nil { t.Fatal(err) }
	if err := firstService.RequestValidatorTransitionHistory(serverNode.ID()); err != nil { t.Fatal(err) }
	waitForRecovery(t, func() bool {
		return firstService.LastValidatorTransitionHeight() == 3 &&
			firstService.ActiveValidatorSet().Fingerprint() == sets[1].Fingerprint()
	}, "the valid prefix to persist before the simulated storage failure")
	if persistedHeight != 3 { t.Fatalf("failed transition advanced durable height to %d", persistedHeight) }
	if err := firstNode.Close(); err != nil { t.Fatal(err) }

	// A restarted process restores the exact durable prefix and asks for the suffix only.
	failSecondTransition = false
	restartedNode, err := NewNode(chainID, clientKey, nil)
	if err != nil { t.Fatal(err) }
	defer restartedNode.Close()
	replayedHeights := make([]uint64, 0, 1)
	restarted, err := NewService(ServiceConfig{
		Node: restartedNode, Validators: sets[0],
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return persistedSet, persistedHeight, nil },
		ProcessValidatorSetTransition: func(next *consensus.ValidatorSet, header core.BlockHeader, cert consensus.CommitCertificate, transition consensus.ValidatorSetTransition) error {
			replayedHeights = append(replayedHeights, header.Height)
			if header.Height <= persistedHeight { return fmt.Errorf("duplicate or stale transition") }
			persistedSet, persistedHeight = next, header.Height
			return nil
		},
	})
	if err != nil { t.Fatal(err) }
	if restarted.LastValidatorTransitionHeight() != 3 || restarted.ActiveValidatorSet().Fingerprint() != sets[1].Fingerprint() {
		t.Fatal("restart did not restore the durable transition prefix")
	}
	if err := restartedNode.Start("127.0.0.1:0"); err != nil { t.Fatal(err) }
	if err := restartedNode.Connect(serverNode.Addr()); err != nil { t.Fatal(err) }
	if err := restarted.RequestValidatorTransitionHistory(serverNode.ID()); err != nil { t.Fatal(err) }
	waitForRecovery(t, func() bool {
		return restarted.LastValidatorTransitionHeight() == 9 &&
			restarted.ActiveValidatorSet().Fingerprint() == sets[2].Fingerprint()
	}, "the restarted node to apply the remaining transition")
	if len(replayedHeights) != 1 || replayedHeights[0] != 9 {
		t.Fatalf("restart replayed heights %v; want only [9]", replayedHeights)
	}
}

func TestValidatorTransitionAcknowledgementRetriesAfterPersistenceFailure(t *testing.T) {
	_, key := keyPair(t)
	_, validatorKey := keyPair(t)
	set, err := consensus.NewValidatorSet([]consensus.Validator{{PublicKey: validatorKey.Public().(ed25519.PublicKey), Power: 1}})
	if err != nil { t.Fatal(err) }
	node, err := NewNode("validator-ack-retry", key, nil)
	if err != nil { t.Fatal(err) }
	defer node.Close()
	fail := true
	calls := 0
	service, err := NewService(ServiceConfig{
		Node: node, Validators: set,
		LoadValidatorSetState: func() (*consensus.ValidatorSet, uint64, error) { return set, 9, nil },
		PersistValidatorTransitionAck: func(peerID string, height uint64, fingerprint string) error {
			calls++
			if fail { return fmt.Errorf("simulated acknowledgement storage failure") }
			return nil
		},
	})
	if err != nil { t.Fatal(err) }
	ack := validatorTransitionAck{HeaderHeight: 9, ValidatorSetFingerprint: set.Fingerprint()}
	message := Message{Type: MessageValidatorTransitionAck, From: "authenticated-peer", Payload: mustJSON(ack)}
	service.handle(message)
	if got := service.TransitionAcknowledgementCount(9); got != 0 { t.Fatalf("failed acknowledgement persistence counted %d peers", got) }
	fail = false
	service.handle(message)
	if got := service.TransitionAcknowledgementCount(9); got != 1 { t.Fatalf("retried acknowledgement count = %d, want 1", got) }
	if calls != 2 { t.Fatalf("persistence callback called %d times, want 2", calls) }
}

func TestValidatorTransitionProofRejectsAdversarialMutations(t *testing.T) {
	const chainID = "validator-transition-adversarial-proof"
	sets, records := buildValidatorRecoveryFixture(t, chainID)
	original := records[0]
	tests := []struct {
		name string
		mutate func(*ValidatorSetTransitionRecord)
	}{
		{"header hash", func(r *ValidatorSetTransitionRecord) { r.Header.Hash = "forged-header-hash" }},
		{"certificate block binding", func(r *ValidatorSetTransitionRecord) { r.Certificate.BlockHash = "forged-certificate-hash" }},
		{"previous set fingerprint", func(r *ValidatorSetTransitionRecord) { r.Transition.PreviousValidatorSetFingerprint = "forged-previous-set" }},
		{"activation height", func(r *ValidatorSetTransitionRecord) { r.Transition.ActivationHeight++ }},
		{"next set fingerprint", func(r *ValidatorSetTransitionRecord) { r.Transition.NextValidatorSetFingerprint = "forged-next-set" }},
		{"validator power mutation", func(r *ValidatorSetTransitionRecord) { r.Transition.Validators[0].Power++ }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			record := original
			record.Transition.Validators = append([]consensus.Validator(nil), original.Transition.Validators...)
			test.mutate(&record)
			if _, err := record.Transition.Verify(record.Header, record.Certificate, chainID, sets[0]); err == nil {
				t.Fatal("adversarial transition proof mutation was accepted")
			}
		})
	}
}
