# Genesis 12–20 Engineering Contracts and Launch Gates

Status: engineering specification; not a claim that these milestones are implemented or launch-ready.

This document defines the minimum acceptance contract for the consolidated hardening program. Implementations must be delivered in tested, reviewable changes on this branch. A checklist item is complete only when its implementation, automated test evidence, and operational evidence exist.

## Dependency order

1. Network transport and peer admission (12) must be hardened before exposing synchronization or RPC to untrusted networks.
2. Consensus safety rules (13) and deterministic state execution (16) define what a node may accept.
3. Durable atomic state transitions (14) must support execution and finality recovery.
4. Verified synchronization and fork choice (15) must consume only finalized, validated state.
5. Validator economics (17) must be deterministic state transitions covered by invariant and adversarial tests.
6. RPC (18) and wallet tooling (19) must use the same canonical validation and signing paths as consensus.
7. Network operations (20) may only publish configurations whose chain identity and protocol versions are pinned and reproducible.

## 12. Network security

### Required implementation
- Use a maintained TLS 1.3 implementation for transport confidentiality and integrity. Do not invent a cryptographic transport protocol.
- Bind the authenticated peer identity to the Ed25519 node identity and the configured chain ID plus genesis hash. Verify identity after the secure channel is established.
- Apply connection limits before allocating expensive handshake work. Track limits independently for total peers, inbound peers, and outbound peers.
- Add bounded per-IP and IPv4/IPv6-prefix admission windows, with explicit trusted-proxy handling (disabled by default).
- Enforce handshake deadlines, read/write deadlines, frame limits, message-type allowlists, and per-message byte/rate budgets.
- Add peer scoring and temporary bans only from attributable protocol violations; never punish peers for ordinary network timeouts alone.
- Document that IP controls are friction, not Sybil resistance. Validator admission remains governed by stake/consensus rules.

### Required tests
- Wrong chain/genesis, wrong peer key, certificate/identity mismatch, handshake replay, malformed and oversized frames.
- Slow handshake, slow reader, connection churn, inbound saturation, outbound saturation, same-IP and same-prefix floods.
- Message floods per peer and global; peer disconnect and ban expiry.
- Test that untrusted forwarded headers cannot spoof source IP.

## 13. Consensus security

### Required implementation
- Publish a versioned protocol specification defining validator membership, quorum calculation, proposal validity, prevote/precommit rules, round changes, lock/valid-round behavior, timeout semantics, commit certificates, evidence windows, and validator-set activation.
- Define safety assumptions explicitly: authenticated validators, less than one-third Byzantine voting power for the relevant validator set, and stated synchrony assumptions for liveness.
- Persist signer anti-double-sign state before releasing signatures. A restart must never permit signing conflicting votes for the same height/round/step.
- Treat conflicting valid votes as evidence; reject conflicting commits and invalid quorum certificates deterministically.
- Define behavior during partitions: safety takes priority; no side may finalize conflicting blocks.

### Required tests/review
- Deterministic simulation with partitions, delayed/reordered/duplicated messages, crash/restart, Byzantine equivocation, validator churn, and clock skew.
- Property tests over quorum intersections and conflicting certificate rejection.
- Independent review by protocol/cryptography engineers is an external launch gate, not something repository tests can self-certify.

## 14. Storage and crash recovery

### Required implementation
- Define one atomic commit boundary for block, transaction index, account state, validator/economic state, consensus metadata, and canonical tip.
- Use a transactional database batch or explicit WAL with sequence numbers, checksums, commit markers, and deterministic replay.
- Never expose partially applied state. On startup, recover committed batches and discard incomplete batches.
- Validate schema version and state root before serving RPC or participating in consensus.
- Add backup creation, restore verification, and documented corruption handling. Do not silently repair ambiguous consensus state.

### Required tests
- Inject process termination/failure before and after every durable write boundary.
- Corrupt, truncate, reorder, duplicate, and bit-flip WAL/database records.
- Verify idempotent replay and identical state roots after restart.
- Long-running restart and backup/restore tests against realistic datasets.

## 15. Block synchronization and fork choice

### Required implementation
- Exchange bounded status and block batches with explicit chain/genesis and protocol version checks.
- Validate headers, parent links, proposer signatures, commit certificates, validator-set history, transaction roots, and state roots before accepting synchronized data.
- Specify a deterministic fork-choice rule consistent with the consensus finality model. Never select a chain by peer assertion, height alone, or accumulated work unless that is the formally specified protocol.
- Reorganization must be transactional and must not cross finalized checkpoints.
- Support resumable synchronization, bounded parallelism, and snapshot verification with authenticated state commitments.

### Required tests
- Competing tips, conflicting finalized certificates, invalid ancestor, missing blocks, stale peers, deep offline recovery, interrupted batch, invalid snapshot, and reorg rollback/replay.
- Multiple independent nodes must converge to the same finalized tip and state root.

## 16. Transaction execution

### Required implementation
- Specify canonical transaction encoding, chain/domain separation, signature rules, nonce semantics, fee accounting, overflow behavior, and action-specific validation.
- Execute each block deterministically from a committed pre-state. Reject invalid transactions without partial state mutation.
- Make duplicate/replay protection persistent and chain-bound.
- Bound transaction bytes, block bytes, execution work, operation counts, and all variable-length collections.
- Define transaction ordering and fee selection deterministically; document whether failed transactions consume fees/nonces.

### Required tests
- Differential execution across independent nodes, fuzz decoding and state transitions, replay across chains, nonce races, integer overflow/underflow, malformed action payloads, and resource exhaustion.
- State-root equality for identical inputs on all supported platforms.

## 17. Validator economics

### Required implementation
- Specify token supply, precision, reward issuance, fee destination, commission, staking activation/unbonding delays, withdrawal, validator eligibility, and slashing formula.
- Make all economic changes deterministic and part of the same atomic block commit.
- Prevent reward creation beyond configured supply/inflation policy and prevent duplicate evidence/slashing.
- Define validator entry/exit and jailed/unjailed transition rules with historical validator-set proofs.
- Treat parameters as versioned chain configuration; changes require the specified governance/upgrade mechanism.

### Required tests
- Conservation/supply invariants, boundary values, repeated evidence, validator churn, commission limits, reward rounding, delayed unbonding, and adversarial economic simulations.

## 18. RPC and developer infrastructure

### Required implementation
- Separate public read-only RPC from privileged operator/admin APIs.
- Keep admin endpoints loopback-only by default; remote administration requires strong authentication, authorization, TLS, audit logs, and explicit opt-in.
- Add request body/response limits, timeouts, concurrency caps, per-IP rate limits, method allowlists, and structured error contracts.
- Expose chain identity, sync/finality status, block/header, transaction lookup/submission, account state, validator state, and health endpoints.
- Publish versioned API schemas, examples, and a minimal maintained SDK.

### Required tests
- Unauthorized admin access, auth bypass, oversized payloads, slow clients, request floods, malformed JSON, method confusion, and RPC result consistency with ledger state.

## 19. Wallet and user infrastructure

### Required implementation
- Use OS-backed secure key storage where available; encrypted export must use a reviewed KDF and authenticated encryption with versioned formats.
- Never log, transmit, or persist plaintext private keys or passwords. Use restrictive file permissions and atomic writes.
- Derive and validate addresses from a documented canonical encoding with checksum and chain/network separation.
- Support transaction construction, offline signing, signature verification, broadcast, balance/history queries, backup and restore.
- Warn users that loss of recovery material means loss of access; do not claim custodial recovery where none exists.

### Required tests
- Wrong password, tampered ciphertext, malformed wallet, file permission checks, interrupted writes, address checksum errors, chain mismatch, signing vectors, and backup/restore.

## 20. Network and launch infrastructure

### Required implementation
- Define reproducible genesis configuration with chain ID, genesis hash, initial allocations, validator set, protocol version, and economic parameters.
- Provide validator/bootstrap node installation and upgrade procedures with pinned release artifacts and checksums.
- Add metrics, structured logs, health/readiness checks, alert thresholds, and privacy-conscious peer diagnostics.
- Define backward-compatible protocol upgrades and a governance/activation procedure with rollback constraints.
- Provide encrypted backups, restore drills, key rotation, incident response, and disaster recovery procedures.

### Required tests and operations
- Reproducible genesis hash on clean machines.
- Fresh node bootstrap, validator join/leave, rolling upgrade, rollback rehearsal, monitoring alert test, backup restore, and multi-region testnet.
- Sustained load, fault injection, partition recovery, and long-duration testnet operation.

## Global release gates

No mainnet release until all are true:

- All required CI checks pass on the exact release commit: build, unit/integration, race detector, static analysis, fuzz corpus, and reproducible build.
- Multi-process testnet demonstrates deterministic convergence and no conflicting finality under the documented fault model.
- Storage crash/recovery and backup/restore drills pass.
- Load and abuse testing establish published capacity limits and safe failure behavior.
- Independent consensus, cryptographic, and application security reviews are completed; findings are fixed and retested.
- Genesis parameters, tokenomics, upgrade process, operator security, monitoring, and incident response are reviewed and approved.
- Release binaries and genesis configuration are reproducible and checksummed.

## Current evidence boundary

Existing repository tests and CI are useful engineering evidence, not proof of production security. TLS deployment, robust IP-prefix abuse controls, formal consensus review, transactional crash-injection coverage, canonical reorganization, independent multi-process testnet results, external audits, and operational drills must not be marked complete until evidence is attached to the release record.
