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
