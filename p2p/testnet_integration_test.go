package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/mempool"
)

// TestFourIndependentBoltNodesProduceAndSynchronizeARealBlock exercises real
// loopback TCP connections, separate databases, transaction gossip, block
// production, block relay, late-join synchronization, and restart recovery.
func TestFourIndependentBoltNodesProduceAndSynchronizeARealBlock(t *testing.T) {
	const chainID = "genesis-local-testnet-v2"
	pub, senderKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	recipientPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	allocations := map[string]uint64{core.AccountID(pub): 1_000_000}

	ledgers := make([]*core.BoltLedger, 4)
	dbPaths := make([]string, 4)
	nodes := make([]*Node, 4)
	services := make([]*Service, 4)
	pools := make([]*mempool.Pool, 4)
	for i := range ledgers {
		dbPaths[i] = filepath.Join(t.TempDir(), "node.db")
		ledger, openErr := core.OpenBoltLedger(dbPaths[i], allocations)
		if openErr != nil { t.Fatalf("open node %d ledger: %v", i, openErr) }
		ledgers[i] = ledger
		t.Cleanup(func() { _ = ledger.Close() })
		pool, poolErr := mempool.New(1000, nil)
		if poolErr != nil { t.Fatal(poolErr) }
		pools[i] = pool
		_, nodeKey, keyErr := ed25519.GenerateKey(rand.Reader)
		if keyErr != nil { t.Fatal(keyErr) }
		node, nodeErr := NewNode(chainID, nodeKey, nil)
		if nodeErr != nil { t.Fatal(nodeErr) }
		nodes[i] = node
		t.Cleanup(func() { _ = node.Close() })
		idx := i
		service, serviceErr := NewService(ServiceConfig{
			Node: node,
			Pool: pool,
			Ledger: ledger,
			AcceptBlock: ledger.ApplyBlock,
			ValidateTransaction: func(tx core.Transaction) error { return tx.Verify() },
		})
		if serviceErr != nil { t.Fatal(serviceErr) }
		services[idx] = service
		if startErr := node.Start("127.0.0.1:0"); startErr != nil { t.Fatalf("start node %d: %v", i, startErr) }
	}

	// Three nodes form a live network. The fourth will join after block 1 exists.
	for _, pair := range [][2]int{{0,1},{1,2}} {
		if err := nodes[pair[0]].Connect(nodes[pair[1]].Addr()); err != nil { t.Fatal(err) }
	}
	waitFor := func(description string, check func() bool) {
		t.Helper()
		deadline := time.Now().Add(4*time.Second)
		for time.Now().Before(deadline) {
			if check() { return }
			time.Sleep(10*time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", description)
	}
	waitFor("initial peer links", func() bool { return nodes[0].PeerCount()==1 && nodes[1].PeerCount()==2 && nodes[2].PeerCount()==1 })

	tx := core.Transaction{Recipient: recipientPub, Amount: 125, Nonce: 1}
	if err := tx.Sign(senderKey); err != nil { t.Fatal(err) }
	if err := services[0].BroadcastTransaction(tx); err != nil { t.Fatalf("broadcast transaction: %v", err) }
	waitFor("transaction gossip at first three nodes", func() bool {
		return pools[0].Len()==1 && pools[1].Len()==1 && pools[2].Len()==1
	})

	selected, err := pools[0].SelectCandidates(ledgers[0].Account, core.FeePolicy{}, mempool.SelectionLimits{MaxTransactions: 100})
	if err != nil { t.Fatalf("select transactions: %v", err) }
	if len(selected.Transactions)!=1 { t.Fatalf("expected one selected transaction, got %d", len(selected.Transactions)) }
	producer := core.BlockProducer{Ledger: ledgers[0], FeePolicy: core.FeePolicy{}}
	block, err := producer.Produce(selected.Transactions, 1)
	if err != nil { t.Fatalf("produce candidate block: %v", err) }
	if err := ledgers[0].ApplyBlock(block); err != nil { t.Fatalf("commit local test block: %v", err) }
	if err := services[0].BroadcastBlock(block); err != nil { t.Fatalf("broadcast committed block: %v", err) }
	waitFor("block relay to nodes 1 and 2", func() bool { return ledgers[1].Height()==1 && ledgers[2].Height()==1 })

	for i:=0; i<3; i++ {
		if ledgers[i].StateRoot()!=ledgers[0].StateRoot() { t.Fatalf("node %d state root diverged", i) }
		tip, tipErr := ledgers[i].BlockByHeight(1)
		if tipErr!=nil || tip.Hash!=block.Hash { t.Fatalf("node %d did not store the canonical block", i) }
	}

	// A late node requests authenticated peer status and downloads the missing block.
	if err := nodes[3].Connect(nodes[0].Addr()); err != nil { t.Fatalf("late node connect: %v", err) }
	if err := services[3].SyncWithPeers(); err != nil { t.Fatalf("request peer sync status: %v", err) }
	waitFor("late node synchronization", func() bool { return ledgers[3].Height()==1 && ledgers[3].StateRoot()==ledgers[0].StateRoot() })

	// Close and reopen the late node's database to verify durable recovery.
	if err := ledgers[3].Close(); err != nil { t.Fatalf("close late node ledger: %v", err) }
	recovered, err := core.OpenBoltLedger(dbPaths[3], allocations)
	if err != nil { t.Fatalf("reopen late node ledger: %v", err) }
	defer recovered.Close()
	if recovered.Height()!=1 || recovered.StateRoot()!=ledgers[0].StateRoot() { t.Fatal("late node database did not recover the synchronized canonical state") }
	recoveredTip, err := recovered.BlockByHeight(1)
	if err != nil || recoveredTip.Hash!=block.Hash { t.Fatal("late node did not recover the synchronized block") }
}
