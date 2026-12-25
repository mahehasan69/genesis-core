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

	nodes := make([]*Node, count)
	services := make([]*Service, count)
	drivers := make([]*consensus.Driver, count)
	received := make([]atomic.Int32, count)
	processErrors := make(chan error, 64)
	for i := 0; i < count; i++ {
		dir := filepath.Join(t.TempDir(), "validator")
		driver, err := consensus.OpenDriver(consensus.DriverConfig{
			ChainID:chainID, Height:1, ValidatorSet:set, PrivateKey:keys[i],
			EnginePath:filepath.Join(dir,"engine.json"),
			SignerJournalPath:filepath.Join(dir,"signer.jsonl"),
			ValidateBlock:func(string)error{return nil},
		})
		if err != nil { t.Fatal(err) }
		drivers[i] = driver
		defer driver.Close()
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
	defer func(){ for _, n := range nodes { _ = n.Close() } }()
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
