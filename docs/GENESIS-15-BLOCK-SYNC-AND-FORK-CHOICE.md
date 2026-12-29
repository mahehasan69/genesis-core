# Genesis 15 — Block Synchronization and Fork Choice

Status: in progress. This document records implementation boundaries; it is not a claim that synchronization or reorganization is production-ready.

## Acceptance contract

A node may advance its canonical state only from a contiguous history whose blocks pass structural validation, whose state transitions pass deterministic execution, and whose commit certificates verify against the validator set active at each height. Peer-reported height, an uncertified suffix, and a larger block count are never fork-choice evidence.

A conflicting certified checkpoint is a safety failure. The node must stop and surface the conflict; it must not resolve it by choosing the longer branch.

## Implemented batches

### Batch 1 — finalized-prefix validation
- Structural validation is separated from deterministic execution of the certified prefix.
- `storage.ValidateFinalizedHistory` obtains the verified checkpoint without applying an unfinalized suffix.
- Adversarial tests prove an invalid uncertified suffix cannot veto a valid finalized prefix, while an invalid certified state transition is rejected.

### Batch 2 — certificate-carrying synchronization
- Bounded block batches carry one commit certificate per block.
- Receivers verify contiguity, block hashes, chain IDs, and each certificate against the historical validator set before invoking the application callback.
- Strict mode rejects legacy block-only synchronization payloads.

### Batch 3 — atomic certified persistence
- Bolt persists a certified block batch, certificate records, transaction indexes, receipts, account state, and tip metadata in one write transaction.
- Runtime validator commits and non-validator synchronization use the same certificate-backed persistence boundary.
- Startup recovery verifies stored certificate-to-block bindings; tests cover batch persistence and restart recovery.

### Batch 4 — resume and safety halt
- Peer maintenance retries sync discovery. The canonical Bolt height is the durable resume cursor; after restart, the node requests from the next uncommitted height.
- Receiving validator-set transition history triggers a fresh sync attempt after proofs are persisted.
- A valid certificate that conflicts with an already canonical block writes a durable safety-halt record, cancels runtime work, closes P2P, and prevents restart from starting the network or proposing new blocks.
- A peer-reported height or tip hash alone cannot trigger a safety halt.

### Batch 5 — account-state commitments and snapshot authentication
- Every chain-bound block produced by the canonical `BlockProducer` commits the deterministic account-state Merkle root in its hashed header.
- Chain-bound ledger application independently recomputes the resulting account map and rejects a missing or mismatched commitment. Genesis commits the initial account root.
- Snapshot account maps are bound to the committed block-header root. A snapshot digest is not treated as a finality proof; certificate verification must use the validator set active at the snapshot height.

### Batch 6 — strict snapshot codec
- `EncodeStateSnapshot` emits the canonical JSON representation only after checking internal commitments and the snapshot digest.
- `DecodeStateSnapshot` enforces the 256 MiB size ceiling, rejects unknown fields and trailing JSON values, and validates the block hash, account root, certificate-to-block binding, and snapshot ID.
- Codec validation is deliberately distinct from consensus authentication: callers must still call `VerifyStateSnapshot` with the historically correct validator set.
- Round-trip, unknown-field, trailing-data, and tampered-digest tests cover the codec boundary.

## Still outstanding

- Authenticated snapshot import into a recoverable ledger. The current snapshot contains account state but is not yet a complete replacement for replaying all canonical history and reconstructing economic/validator state.
- Persist sync cursors and resume interrupted transfers without skipping or duplicating heights.
- Connect certificate-gated fork choice to a transactional canonical ledger reorganization that cannot cross finality.
- Deep offline recovery, broader multi-node sync convergence, interrupted-batch tests, and rollback/replay tests.

## Required tests

- Competing tips, conflicting finalized certificates, invalid ancestor, missing blocks, stale peers, deep offline recovery, interrupted batches, invalid snapshots, and reorganization rollback/replay.
- Multiple independent nodes converge to the same finalized tip and state root.
- No canonical mutation occurs before the entire batch's certificates and state transitions have been verified.

## Safety boundary

The current fork-choice selector is a decision primitive; it does not mutate a ledger. The current P2P block batch transport is not yet sufficient evidence of finality by itself. Do not expose it as trustless synchronization or use it to reorganize canonical state until the remaining acceptance items above are implemented and tested.
