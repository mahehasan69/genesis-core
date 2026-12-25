# Genesis Core Network Integration v0.6

**Status: experimental integration layer. Not a production decentralized network.**

## Implemented

- Static bootstrap addresses through `Service.Bootstrap`.
- Bounded in-memory transaction pool with signature checks, transaction-ID deduplication, per-sender nonce conflict checks, capacity limits, and removal of included transactions.
- Application service attached before a node starts or connects.
- Optional mempool integration; the application supplies policy checks and removes transactions after block inclusion.
- Validated transaction, block, consensus-proposal, and consensus-vote message routing.
- Bounded duplicate-message cache (default 10,000 message IDs).
- Gossip relay for accepted transactions, blocks, and votes.
- Block-range request and bounded batch response (maximum 100 blocks per batch).
- Four-node TCP gossip test, bootstrap test, and block request/response test.

## Trust boundaries

Every received transaction is signature-checked before the application callback. Blocks must pass their hash check and then the application's `AcceptBlock` callback. Votes must verify against the configured validator set before the application's vote callback. The callbacks remain responsible for account state, block linkage, validator/height/round policy, and durable storage.

Block synchronization is deliberately a small request/response primitive. It does not establish a canonical chain, prove a peer's history, negotiate a common ancestor, or recover from competing forks. The application must validate every returned block before committing it. Responses are broadcast to connected peers because this milestone does not yet include authenticated per-peer request routing.

## Configuration

Create the `Node`, attach it with `NewService`, then start the node and bootstrap configured seed addresses. Attaching after start/connect is rejected. Use stable, operator-controlled bootstrap addresses for local testing only.

## Mempool boundaries

The pool is volatile and bounded by item count, not a persistent or fee-market mempool. It does not reserve balances, infer the next valid account nonce from ledger state, evict by fee, or guarantee transaction ordering. Configure a policy callback against current application state and rebuild the pool after restart.

## Still missing

- Dynamic peer discovery/DHT and peer scoring.
- Authenticated peer roles and validator authorization at the transport layer.
- Per-peer request correlation, targeted responses, fork choice, common-ancestor discovery, and robust reorg handling.
- Persistent mempool, durable consensus WAL, crash recovery, TLS/encryption, rate limiting, quotas, and Sybil resistance.
- Formal protocol analysis, fuzzing, adversarial network tests, and independent security audit.

Do not expose this prototype directly to the public internet or use it to secure real assets.
