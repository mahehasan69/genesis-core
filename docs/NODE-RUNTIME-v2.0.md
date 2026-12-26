# Genesis 2.0 — Node Runtime and Operator CLI

This milestone adds a long-running local node process, persistent per-node identity and data, an HTTP operator API, and CLI commands.

## Build and test

Requirements: Go 1.23 or later.

```powershell
go test ./...
go test -race ./...
go vet ./...
go build -o genesis.exe ./cmd/genesis
```

## 1. Create two wallets

In PowerShell, from the repository root:

```powershell
go run ./cmd/genesis wallet --key-file .\alice.key
go run ./cmd/genesis wallet --key-file .\bob.key
```

Save Alice's and Bob's printed public addresses. Keep both private key files secret. Alice's address will receive the test genesis allocation.

## 2. Initialize node A

Replace `ALICE_PUBLIC_KEY_HEX` with Alice's printed address:

```powershell
go run ./cmd/genesis init --config .\node-a\genesis.json --data-dir .\node-a --chain-id genesis-local-v2 --listen 127.0.0.1:26656 --api 127.0.0.1:8545 --genesis-account ALICE_PUBLIC_KEY_HEX --genesis-balance 1000000
```

## 3. Initialize node B

Use the exact same chain ID and genesis account/balance, but a separate data directory, P2P port, and API port:

```powershell
go run ./cmd/genesis init --config .\node-b\genesis.json --data-dir .\node-b --chain-id genesis-local-v2 --listen 127.0.0.1:26657 --api 127.0.0.1:8546 --genesis-account ALICE_PUBLIC_KEY_HEX --genesis-balance 1000000 --seeds 127.0.0.1:26656
```

The nodes generate different `node.key` transport identities. They must use identical genesis allocations and chain ID. Never copy one node's `node.key` over another node's key.

## 4. Start both nodes

Open two PowerShell terminals.

Terminal A:

```powershell
go run ./cmd/genesis start --config .\node-a\genesis.json
```

Terminal B:

```powershell
go run ./cmd/genesis start --config .\node-b\genesis.json
```

Each node stores its own bbolt ledger and persistent mempool under its data directory. Stop with Ctrl+C.

## 5. Check connectivity

In a third terminal:

```powershell
go run ./cmd/genesis status --api http://127.0.0.1:8545
go run ./cmd/genesis status --api http://127.0.0.1:8546
go run ./cmd/genesis peers --api http://127.0.0.1:8545
```

Both nodes should report the same chain ID, genesis height, genesis hash, and state root. The peer endpoint should show the authenticated peer identity.

## 6. Submit and produce a local test transaction

Submit Alice-to-Bob transfer to node A:

```powershell
go run ./cmd/genesis transfer --key-file .\alice.key --to BOB_PUBLIC_KEY_HEX --amount 25 --nonce 1 --api http://127.0.0.1:8545
```

Produce one local development block on node A:

```powershell
go run ./cmd/genesis produce --api http://127.0.0.1:8545
```

Then inspect both nodes:

```powershell
go run ./cmd/genesis status --api http://127.0.0.1:8545
go run ./cmd/genesis status --api http://127.0.0.1:8546
```

The second node should receive the committed block over P2P and reach the same height and state root. If you send another transaction from Alice, increment the nonce.

## Operator commands

- `genesis init`: create a node configuration and unique Ed25519 transport identity.
- `genesis start`: open the persistent ledger, start TCP P2P, reconnect static seeds, and serve the local API.
- `genesis status`: query chain height, tip hash, state root, peers, and pending transaction count.
- `genesis peers`: list authenticated peer identities and last-seen information.
- `genesis sync`: request chain status and missing block ranges from connected peers.
- `genesis wallet`: create a local Ed25519 wallet key file.
- `genesis transfer`: sign a legacy test transaction and submit it to a node API.
- `genesis produce`: create and commit a development block from eligible mempool transactions.

## Local HTTP API

The unauthenticated API binds only to `localhost` or a loopback IP address:

- `GET /health`
- `GET /status`
- `GET /economics/status` (experimental, non-canonical staking/governance sidecar)
- `GET /peers`
- `POST /tx`
- `POST /sync`
- `POST /produce`

Do not expose this API on a LAN or public interface. Remote API authentication is not implemented.

## Consensus and safety boundary

`produce` is deliberately available only when `dev_mode` is true. It is a local development coordinator, not validator consensus. A node can commit a block locally and relay it, but concurrent independent producers can create conflicting candidates. The current protocol does not yet implement a complete production BFT consensus path, automatic fork choice, or safe reorganization.

The P2P transport uses signed Ed25519 messages but is not a complete secure public-network transport. Do not expose experimental peers to untrusted networks. Use disposable local balances only; no real funds or public launch.

## Economic policy configuration

`genesis init` accepts `--max-validators`, `--min-self-bond`, `--max-validator-power`, `--unbonding-blocks`, `--slash-double-sign-ppm`, `--slash-downtime-ppm`, `--slash-burn-ppm`, `--block-reward`, `--community-tax-ppm`, `--max-commission-ppm`, `--max-supply`, `--governance-deposit`, `--governance-voting-blocks`, `--governance-quorum-ppm`, `--governance-pass-ppm`, and `--governance-timelock-blocks`. All nodes must use identical policy values; the policy is committed into new genesis fingerprints. Defaults keep issuance and governance disabled.

The runtime opens `economics.json` and exposes `/economics/status`, but this store is currently separate from the canonical bbolt ledger and is not replicated by P2P. The endpoint marks it `canonical: false`. Staking actions are not yet executable as canonical transactions.

Both persistent ledger backends (bbolt and JSON) are bound to the configured genesis fingerprint as well as chain ID and allocations. Reusing an existing database with a changed tokenomics/genesis configuration is rejected rather than silently opening the old ledger under a new network identity.

The genesis-binding metadata requires the current bbolt and JSON persistence schemas. Older experimental databases without a stored genesis fingerprint are rejected; there is no automatic schema migration yet. Keep a backup before upgrading a development database, and use a fresh testnet data directory if the old database cannot be safely migrated.

The regular `GET /status` response also exposes `economic_state_root`, the canonical root committed in the current block header. This currently remains the empty-state root because economic actions are not yet enabled in canonical execution; `/economics/status` remains the separate non-canonical sidecar view.
