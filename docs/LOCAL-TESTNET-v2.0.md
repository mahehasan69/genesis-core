# Genesis 2.0 — Local Testnet Integration

## Purpose

This milestone adds an end-to-end local testnet acceptance test. It exercises four independent Genesis nodes over real loopback TCP sockets, each with a separate bbolt database.

This is a developer test harness, not a public network or a production node distribution.

## Run it

Requirements: Go 1.23 or later.

From the repository root:

```sh
go test ./p2p -run TestFourIndependentBoltNodesProduceAndSynchronizeARealBlock -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## What the acceptance test does

1. Creates four independent bbolt databases with the same deterministic genesis allocation.
2. Starts four TCP nodes on ephemeral loopback ports, each with a distinct Ed25519 transport identity.
3. Connects three nodes in a peer chain and verifies the authenticated peer links.
4. Signs a transfer and gossips it through the connected nodes into independent mempools.
5. Selects the transaction and creates a candidate block using the block producer.
6. Applies the block to the first node's canonical ledger and broadcasts the committed block through the peer network.
7. Verifies the other connected nodes store the same block hash and state root.
8. Connects the fourth node after block 1 exists and requests peer status.
9. Exercises bounded block synchronization into the late node's independent database.
10. Closes and reopens the late node's database and verifies recovered height, state root, and block hash.

## Important consensus boundary

The integration test deliberately uses a test coordinator to choose and apply one candidate block on node 0. It then broadcasts that already-committed block to the other nodes. This does **not** demonstrate distributed BFT consensus, validator election, fork choice, or safe conflict resolution. The current consensus engine remains experimental and is not a production consensus protocol.

## Manual local commands

The current `cmd/genesis` executable is still a genesis-information demo. It is not yet a long-running node daemon and does not expose RPC commands for transaction submission or block production. Use the integration test above to exercise the real multi-node TCP and ledger path until the node runtime and operator CLI are implemented.

## Safety

Use only disposable local test data. Do not expose these experimental nodes to the public internet, use real funds, or treat successful CI as a security audit.
