# Genesis 10.0 — Core Protocol Reliability and Security

This milestone consolidates cross-package regression coverage for the existing Genesis prototype. Passing these tests is not a claim that the network is production-ready.

## Verification matrix

| Area | Automated coverage |
|---|---|
| Consensus safety and liveness | Existing weighted quorum intersection and lock/timeout safety tests, plus all six arrival orders for a valid three-validator prevote/precommit quorum. |
| Transaction execution and state transitions | Existing canonical ledger, invalid-block atomicity, cross-backend parity, economic action, receipt and state-root tests; a fuzz target exercises arbitrary transaction JSON decoding and signature verification. |
| Mempool limits and spam resistance | Existing capacity, duplicate, nonce conflict, fee policy, durable restart and block-selection tests; new load test verifies hard capacity and invalid-signature rejection, and a concurrent same-nonce test verifies one accepted transaction. |
| P2P security and resilience | Existing Ed25519 message authentication, tamper rejection, chain/genesis handshake, frame-size and reconnect tests; new tests ensure disconnected peers are removed and cannot be used for direct sends. |
| Persistent storage crash recovery | Existing atomic persistent-ledger and bbolt restart tests; new JSONL archive test confirms a truncated final record fails closed. |
| Block synchronization and fork handling | Existing header-chain and multi-node synchronization tests; fork analysis retains both competing tips without selecting a winner. |
| Validator economics and slashing | Existing stake, rewards, supply invariant, signed double-sign evidence, jail and replay-protection tests; new boundary test rejects evidence at the offence height. |
| RPC/API reliability | Existing loopback-only binding, query, pagination, status and economic endpoint tests; new health-method/content-type and unknown-route tests. |

## Architecture boundaries still open

- The round engine is a deterministic consensus state machine. It is not, by itself, a proof of asynchronous Byzantine consensus safety/liveness under arbitrary network schedules. Production deployment still needs a fully specified protocol, independent review, and multi-process adversarial testnet.
- The mempool has a hard transaction-count cap and block-selection count/resource/encoded-byte limits. Per-IP admission throttling, per-account quotas, fee-market economics under sustained load, and bounded total serialized pool bytes need dedicated policy design before public exposure.
- P2P uses authenticated Ed25519 messages, chain/genesis binding, a one-megabyte frame cap, and peer maintenance. Peer quotas, connection admission controls, transport encryption, eclipse resistance, and Sybil resistance are not established by these tests.
- The JSONL archive detects malformed/truncated records and fails closed. It is a prototype archive, not a database-grade transactional WAL. Canonical ledger storage has separate persistent JSON and bbolt implementations with atomic batch/restart tests.
- Fork analysis is diagnostic only. It identifies common ancestry and competing tips; it deliberately does not select or reorganize a canonical chain. Fork choice and verified block synchronization must remain consensus-controlled.
- The operator API binds to loopback because remote authentication is not implemented. These tests do not authorize exposing it to the public internet.
- Passing CI is necessary but insufficient for launch. A multi-machine testnet, sustained load testing, fault injection, independent cryptographic/protocol audit, operational monitoring, and recovery drills remain launch gates.

## CI gates

The repository workflow builds the operator CLI, runs all unit/integration tests, runs the race detector, and runs go vet ./.... Fuzz targets run their seed corpus under ordinary go test; longer fuzz campaigns should be run separately before release.
