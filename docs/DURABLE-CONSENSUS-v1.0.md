# Durable Consensus Recovery v1.0

**Status: experimental local persistence layer. Not production BFT and not an audited WAL.**

## Durable engine

`DurableRoundEngine` wraps the experimental in-memory `RoundEngine`. Each operation is evaluated against a private copy. The complete resulting state is serialized and persisted before the new state is published to the live wrapper. If persistence fails, the previous in-memory state remains active.

Persisted state includes:
- Chain ID, height, round, and canonical validator-set fingerprint
- Accepted signed proposal and its valid-round certificate
- Collected prevotes and precommits
- Per-validator vote-decision index
- Current lock and commit marker
- Signed equivocation evidence

The state file uses a SHA-256 checksum, strict JSON decoding, a temporary file in the same directory, owner-only file permissions, file synchronization, atomic rename, and directory synchronization.

## Recovery checks

On open, Genesis checks the checksum, schema version, chain/height configuration, validator-set fingerprint, proposal signature and round context, every stored vote signature and context, vote-index keys, lock/commit consistency, and equivocation evidence signatures. Corrupt or incompatible state fails closed; it is never silently replaced with a fresh engine.

## API shape

- `OpenDurableRoundEngine(path, chainID, height, validatorSet)`
- `AcceptProposal(proposal, validateBlock)`
- `AddVote(vote)`
- `AdvanceRound(nextRound, timeoutElapsed)`
- `Snapshot()`
- `Evidence()`

Applications should use the durable wrapper for every consensus transition rather than retaining or mutating a separate in-memory engine.

## Important boundaries

This is a checksummed atomic state checkpoint written on every wrapper transition, not an append-only event WAL. The application-supplied block validator is called when a proposal is accepted; recovery validates the persisted proposal's signatures and context but does not independently re-fetch or re-execute its block. The application must reconcile recovered consensus state with its durable canonical block/state database before resuming signing or serving.

The existing low-level `RoundEngine` remains available and is not automatically durable. The signer guard remains a separate protection and all validator signing paths must continue to use it. The prototype still lacks complete timeout certificates, nil-vote handling, validator-set transitions, fork choice, safe reorganization, formal safety/liveness proof, production network defenses, and independent security audit.

Do not use this prototype to secure real assets.


## v1.1 verification notes

The v1.1 test suite adds concurrent vote submission through the serialized durable wrapper and repeated reopen checks after a quorum lock is persisted. These tests exercise application-level concurrency and recovery determinism; they are not a substitute for power-loss testing on each supported filesystem.

### Crash and storage failure boundaries

The write sequence is: create a temporary file in the target directory, set restrictive permissions, write the complete envelope, synchronize the file, close it, atomically rename it over the target, then synchronize the containing directory. A failure before rename should leave the prior target intact on filesystems that provide the documented same-filesystem atomic-rename behavior. A failure after rename is inherently ambiguous to the running process: the new name may already be visible even if directory synchronization reports an error. Operators must stop the node and recover from disk rather than continue signing based on stale in-memory state.

Atomic rename and fsync guarantees vary by operating system, filesystem, mount options, and storage hardware. The checksum detects accidental corruption but cannot detect a valid older state being maliciously restored. Rollback resistance requires an external monotonic anchor or independently protected checkpoint.

### Application restart procedure

1. Stop consensus signing and network participation before recovery.
2. Open the durable engine with the expected chain ID, height, and validator set.
3. Reconcile its committed hash with the application's independently durable canonical block database.
4. If either side disagrees, keep the validator offline and investigate; do not automatically rewrite either database or select a fork.
5. Resume only after the application has established that consensus and canonical ledger state agree.

The wrapper does not atomically commit the consensus state file and the application ledger/archive as one transaction. That cross-database commit protocol remains future work.


## v1.1 additions: fail-closed writes and ledger reconciliation

The durable wrapper now becomes unavailable for further consensus transitions after any persistence error. This is deliberately conservative: a failure after atomic rename but before directory synchronization may leave the new file visible even though the operation returned an error. The process must reopen and validate the on-disk state before proceeding. The in-memory snapshot is not advanced on a failed call.

Applications can call `ReconcileCommittedBlock(canonicalHeight, canonicalHash)` after loading the durable engine. It succeeds only when the engine has a committed hash and both the canonical ledger height and hash exactly match the consensus decision. A mismatch is reported; the method does not repair, overwrite, or reorganize either database.

Tests now cover a simulated error after rename, rejection of later transitions until reopen, and matching/mismatching canonical ledger tips. These are deterministic fault simulations, not physical power-cut tests.
