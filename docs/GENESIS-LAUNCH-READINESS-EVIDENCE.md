# Genesis Launch Readiness — Engineering Evidence

Last updated: 2026-12-26

This record distinguishes repository implementation from operational evidence. A feature is not production-ready merely because it compiles or has a unit test.

## P2P networking

Implemented on the Genesis 12 engineering branch:
- Mutual TLS 1.3 transport using the Go standard library.
- Self-signed Ed25519 node certificates, validated on both sides and bound to the signed P2P hello peer ID.
- Chain ID and genesis fingerprint checks during peer handshake.
- Bounded inbound connection slots and per-IP / IPv4 /24 / IPv6 /64 admission windows.
- Separate outbound dial budgets per resolved IP and network prefix.
- Bounded source tracking with expiry cleanup.
- 1 MiB frame cap, explicit protocol message-type allowlist, per-peer and global message budgets.
- Handshake, read and write deadlines.
- Automated tests for IPv4/IPv6 normalization, limits, concurrency, TLS identity, unknown message injection and rate-limit disconnects.

Still incomplete:
- Peer scoring and carefully attributable temporary bans.
- Production peer discovery/bootstrap diversity, Sybil/eclipse resistance and validator allowlisting.
- Load testing under distributed sources, NAT-heavy environments and real network impairment.
- Independent cryptographic/network security review and public testnet operational evidence.

IP limits are abuse friction, not Sybil resistance. A self-signed node certificate proves possession of the corresponding node key; it does not grant validator authority.

## Consensus security

Existing repository foundations include weighted strict-greater-than-two-thirds quorum verification, proposal/vote signatures, lock and valid-round checks, timeout certificates, equivocation evidence, durable round-engine snapshots, and a signer journal that fsyncs decisions before releasing signatures.

Added in this engineering batch:
- A deterministic partition simulation in which a Byzantine proposer equivocates and two isolated validator groups cannot finalize either branch.
- Existing exhaustive weighted-quorum intersection tests remain part of the suite.

Still incomplete:
- A formally reviewed, versioned protocol specification and proof matching the exact implementation.
- Model checking and long-duration adversarial simulations covering partitions, delayed/reordered/duplicated traffic, clock behavior, validator-set changes and crash/restart combinations.
- Cross-process signer-key exclusivity and operational key custody review.
- Independent consensus and cryptographic audits.

The consensus engine remains experimental and is not certified production BFT.

## Fork choice and recovery

Added a certificate-gated finalized-prefix selector:
- Verifies each candidate history's structural chain and transaction signatures.
- Requires the caller to supply deterministic state-transition validation for each block.
- Verifies contiguous commit certificates against the validator set for each height.
- Chooses only the highest verified finalized prefix; unfinalized tip height cannot win.
- Rejects conflicting finalized histories and inconsistent validator-set history.

Still incomplete:
- This selector is not yet integrated with the canonical Bolt ledger.
- No transactional rollback/replay or state/index/economic reorganization implementation is enabled.
- Snapshot synchronization, deep offline recovery and crash-injected reorg tests remain required.

Until those are implemented, nodes must fail closed on conflicting canonical histories; do not perform a height-based reorganization.

## Automated tests and verification

The repository CI workflow runs:
- CLI build.
- Unit and integration tests.
- Go race detector.
- `go vet`.

The suite already includes four-validator authenticated TCP consensus integration, independent Bolt-ledger multi-node synchronization, validator transition recovery, durable consensus restart tests and weighted quorum properties. This branch adds message abuse tests, fork-choice certificate tests and partition simulation.

The final branch head must pass the complete workflow. Stress, fuzz-duration, fault-injection and reproducible-build evidence are additional release gates.

## Independent security audits

<emph>Not complete.</emph>

An external, independent team must review consensus safety/liveness, cryptographic protocol and key custody, state execution/economics, P2P and RPC attack surfaces. Findings must be published or tracked, fixed and retested. Repository tests cannot substitute for this.

## Public testnet infrastructure

<emph>Not deployed.</emph>

The current node runtime does not yet wire a configured validator private key into the durable consensus Driver and ValidatorService lifecycle. The existing four-validator TCP tests exercise those components in-process, but they are not a deployed, independently operated public testnet.

Before public testnet:
1. Add explicit validator-key provisioning and secure file permissions or supported external signer integration.
2. Wire the durable Driver, ValidatorService, block proposal/execution, commit certificate persistence and next-height validator transitions into the node runtime.
3. Add reproducible genesis manifests, pinned release artifacts and checksums.
4. Deploy geographically separated bootstrap and validator nodes with monitoring, alerting, encrypted backups and incident procedures.
5. Run sustained load, partition, churn, upgrade/rollback and restore drills with public status reporting.

## Release decision

**Genesis is not mainnet-ready.** Do not launch a public token or accept production value until the incomplete items above have implementation, test, deployment and independent review evidence attached to the exact release commit.
