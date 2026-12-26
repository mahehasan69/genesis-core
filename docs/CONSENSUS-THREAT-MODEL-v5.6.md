# Consensus Threat Model and Safety Assumptions — v5.6

## Security objective

Genesis uses weighted validator voting with strict greater-than-two-thirds quorum certificates. The implementation is intended to prevent two conflicting blocks from being accepted as finalized at the same height, provided the assumptions below hold. This document is an engineering argument and test map, not a formal proof or an audit report.

## Assumptions

1. Ed25519 signatures cannot be forged and SHA-256 collision resistance holds.
2. Byzantine voting power is strictly less than or equal to one-third of the active validator-set power.
3. Honest validators protect their signing keys and do not roll back or replace their signer journal with an older copy.
4. Honest validators use one durable driver and signer guard for each chain/height/key.
5. The validator set active at each height is the set authenticated by the previous finalized transition, not a peer-supplied untrusted list.
6. Liveness additionally requires eventual network synchrony, reachable honest validators, and an application that schedules and delivers timeout messages. Safety must not depend on message timing.

## Implemented safeguards

- Weighted quorum calculation uses strict greater-than-two-thirds voting power.
- Exhaustive small-set property tests verify that any two quorums intersect in more than one-third of total power and cannot intersect only in a Byzantine subset of at most one-third.
- The signer journal persists vote, proposal and timeout decisions before exposing signatures.
- Proposal signing is restricted to the deterministic proposer and prevents a second distinct proposal payload at the same height and round.
- Signed conflicting votes, proposals and timeouts can be retained as independently verifiable evidence.
- A timeout lock claim includes a signed prevote quorum proof; the timeout signature commits to that proof.
- Later-round proposals carry a verified timeout certificate and obey its highest lock. The local durable lock is independently enforced.
- Commit certificates require canonical, signed precommits with strict quorum power.
- Validator-set transitions are authorized by the old set's commit certificate and activate at the exact next height.
- Durable consensus recovery validates the stored journal and fails closed on inconsistent state.
- The finality archive validates the full trusted-anchor chain, rejects conflicting finalized blocks, and archives a commit certificate before canonical ledger application. Execution is preflighted without mutation.

## Liveness boundaries

The host application owns deadline scheduling and invokes timeout handling. The engine does not run its own clock. The application also owns block availability, execution validation callbacks, ledger application, validator-key provisioning, and recovery orchestration. Network retries and peer maintenance do not constitute a proof of liveness under arbitrary partitions.

## Remaining security work

- A machine-checked or independently reviewed proof of lock/valid-round safety across all rounds and validator-set transitions.
- Model checking or state-space exploration beyond the bounded quorum-intersection property tests.
- Byzantine simulations with equivocation, selective message delivery, delayed messages, crashes, restarts and partition healing across many independent processes.
- Signer-journal rollback protection against filesystem snapshots, cloned disks and compromised hosts.
- External cryptographic and protocol audit, plus a documented response to every finding.

Until these are completed, Genesis consensus is experimental. Do not use it to secure public funds or describe it as production BFT.
