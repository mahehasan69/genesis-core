package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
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
				_, _, processErr := d.HandleTimeout(m)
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
			t.Fatalf("validator %d stayed in round %d; expected timeout quorum to advance it",i,got)
		}
	}
}
