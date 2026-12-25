# Genesis Core Network Integration v0.7

**Status: experimental integration layer. Not a production decentralized network.**

## Implemented

- Static bootstrap addresses through `Service.Bootstrap`.
- Bounded transaction pool with signature checks, transaction-ID deduplication, per-sender nonce conflict checks, capacity limits, and optional durable JSON persistence using atomic file replacement.
- Pool recovery validates every persisted transaction and fails closed on corrupt, duplicate, conflicting, or over-capacity state.
- Application service attached before a node starts or connects.
- Optional mempool integration; the application supplies policy checks and removes transactions after block inclusion.
- Validated transaction, block, consensus-proposal, and consensus-vote message routing.
- Bounded duplicate-message cache (default 10,000 message IDs).
- Gossip relay for accepted transactions, blocks, and votes.
- Block-range request and bounded batch response (maximum 100 blocks per batch).
- Four-node and six-node TCP gossip tests, bootstrap tests, block request/response test, peer heartbeat/health tests, and maintenance shutdown test.

## Trust boundaries

Every received transaction is signature-checked before the application callback. Blocks must pass their hash check and then the application's `AcceptBlock` callback. Votes must verify against the configured validator set before the application's vote callback. The callbacks remain responsible for account state, block linkage, validator/height/round policy, and durable storage.

Block synchronization is deliberately a small request/response primitive. It does not establish a canonical chain, prove a peer's history, negotiate a common ancestor, or recover from competing forks. The application must validate every returned block before committing it. Responses are broadcast to connected peers because this milestone does not yet include authenticated per-peer request routing.

## Configuration

Create the `Node`, attach it with `NewService`, then start the node and bootstrap configured seed addresses. Attaching after start/connect is rejected. Use stable, operator-controlled bootstrap addresses for local testing only.

## Peer lifecycle

The node exposes peer last-seen snapshots, signed ping/pong heartbeats, idle-peer pruning, and a cancellable maintenance loop that retries configured seed addresses. This is static-seed reconnection, not peer discovery. Operators must choose heartbeat and idle thresholds appropriate to network latency. A peer can still be malicious while sending valid heartbeats.

## Mempool boundaries

The default `New` pool is volatile; `Open(path, capacity, policy)` enables local JSON persistence and reload. Writes use a temporary file, restrictive file permissions, sync, and atomic rename. This is not a database-backed or fee-market mempool. It does not reserve balances, infer the next valid account nonce from ledger state, evict by fee, or guarantee transaction ordering. Configure a policy callback against current application state and rebuild the pool after restart.

## Still missing

- Dynamic peer discovery/DHT and peer scoring.
- Durable consensus WAL and restart recovery for validator signing state.
- Authenticated peer roles and validator authorization at the transport layer.
- Per-peer request correlation, targeted responses, fork choice, common-ancestor discovery, and robust reorg handling.
- Durable consensus WAL, crash recovery for validator signing state, TLS/encryption, rate limiting, quotas, and Sybil resistance.
- Formal protocol analysis, fuzzing, adversarial network tests, and independent security audit.

Do not expose this prototype directly to the public internet or use it to secure real assets.
