# Genesis 3.0 — Canonical Genesis Identity

Genesis 3.0 binds node configuration and peer admission to one deterministic genesis fingerprint.

## Canonical fingerprint

`core.CalculateGenesisHash` computes a domain-separated SHA-256 commitment over:

- The exact chain identifier.
- The complete initial allocation set and (since Genesis 3.2) the initial validator set.
- Each allocation's canonical lowercase 32-byte Ed25519 public-key address.
- Each allocation balance; each validator public key and voting power.

Allocations are sorted by decoded public-key bytes before hashing, so map iteration order cannot change the result.

## Node configuration

`nodeapp.Init` calculates and stores `genesis_hash` in the node configuration. An explicitly supplied fingerprint must match. `nodeapp.Load` and `nodeapp.Open` independently recompute the value and reject altered or missing fingerprints.

The CLI displays the fingerprint after initialization. Operators must distribute the same chain ID and genesis allocation file to every node.

## Peer admission

P2P protocol v0.8 includes the current versioned genesis fingerprint in its signed hello handshake. Nodes with the same chain ID but different genesis fingerprints cannot connect. The runtime uses `NewNodeWithGenesis`; the lower-level `NewNode` remains available for embedded/test networks that deliberately do not configure a genesis fingerprint.

## Tests

- Genesis hash is independent of map iteration order.
- Chain ID and any allocation change alter the fingerprint.
- Non-canonical addresses are rejected.
- Config loading rejects altered allocations.
- P2P handshakes reject a different fingerprint and accept a matching fingerprint.
- Existing local runtime integration tests verify nodes initialized from the same genesis can connect and synchronize.

Run:

```sh
go test ./core -run Genesis -count=1 -v
go test ./nodeapp ./p2p -count=1
go test ./...
go test -race ./...
go vet ./...
```

## Upgrade note

The node configuration now requires `genesis_hash`, and P2P protocol v0.8 is not wire-compatible with earlier protocol versions. Back up existing node data and use a deliberate configuration migration before upgrading any existing experimental network.

## Safety boundary

A genesis fingerprint prevents accidental cross-genesis peer connections. It does not establish validator membership, consensus safety, token economics, or production network security. Genesis remains experimental.
