# Genesis 15 — Block Synchronization and Fork Choice

Status: in progress. This document records implementation boundaries; it is not a claim that synchronization or reorganization is production-ready.

## Acceptance contract

A node may advance its canonical state only from a contiguous history whose blocks pass structural validation, whose state transitions pass deterministic execution, and whose commit certificates verify against the validator set active at each height. Peer-reported height, an uncertified suffix, and a larger block count are never fork-choice evidence.

A conflicting certified checkpoint is a safety failure. The node must stop and surface the conflict; it must not resolve it by choosing the longer branch.

## Batch 1 — finalized-prefix validation

Implemented:
1. Separate structural validation of the candidate history from deterministic execution of the certified prefix.
2. Expose `storage.ValidateFinalizedHistory` so synchronization code can obtain the verified checkpoint without applying an unfinalized suffix.
3. Add adversarial tests proving an invalid uncertified suffix cannot veto a valid finalized prefix, while an invalid certified state transition is rejected.

Not yet implemented:
## Batch 2 — certificate-carrying synchronization

Implemented:
1. Bounded block batches carry one commit certificate per block.
2. Receivers verify contiguity, block hashes, chain IDs, and each certificate against the historical validator set before invoking the application callback.
3. Strict mode rejects legacy block-only synchronization payloads.

## Batch 3 — atomic certified persistence

Implemented:
1. Bolt persists a certified block batch, certificate records, transaction indexes, receipts, account state, and tip metadata in one write transaction.
2. Runtime validator commits and non-validator synchronization use the same certificate-backed persistence boundary.
3. Startup recovery verifies stored certificate-to-block bindings; tests cover batch persistence and restart recovery.

Not yet implemented:
- Persist sync cursors and resume interrupted transfers without skipping or duplicating heights.
- Connect certificate-gated fork choice to a transactional canonical ledger reorganization that cannot cross finality.
- Verify snapshots against authenticated state roots and exercise deep offline recovery.

## Required tests

- Competing tips, conflicting finalized certificates, invalid ancestor, missing blocks, stale peers, deep offline recovery, interrupted batches, invalid snapshots, and reorganization rollback/replay.
- Multiple independent nodes converge to the same finalized tip and state root.
- No canonical mutation occurs before the entire batch's certificates and state transitions have been verified.

## Safety boundary

The current fork-choice selector is a decision primitive; it does not mutate a ledger. The current P2P block batch transport is not yet sufficient evidence of finality by itself. Do not expose it as trustless synchronization or use it to reorganize canonical state until the remaining acceptance items above are implemented and tested.


## Batch 4 — resume and safety halt

Implemented:
1. Peer maintenance retries sync discovery when peers are connected. The canonical Bolt height is the durable resume cursor; after a restart, the node requests from the next uncommitted height.
2. Receiving validator-set transition history triggers a fresh sync attempt, so batches rejected for missing historical validator sets can be retried after proofs arrive.
3. A valid certificate that conflicts with an already canonical block writes a durable safety-halt record, cancels runtime work, closes P2P, and prevents restart from starting the network or proposing new blocks.

A peer-reported height or tip hash alone is not treated as a certified conflict and cannot trigger a safety halt.

Still outstanding: snapshot authentication, deep offline recovery, broader multi-node sync convergence, and certified fork-choice/reorganization integration.


## Account-state commitments and snapshots

Every chain-bound block produced by the canonical `BlockProducer` commits the deterministic account-state Merkle root in its hashed header. The producer computes the candidate root by replaying the exact transition against a private ledger copy; it does not derive a root from only the touched accounts. Chain-bound ledger application independently recomputes the resulting account map and rejects a block whose commitment is absent or mismatched. Genesis commits the initial account root as well.

Portable state snapshots bind their account map to the committed block-header root. A snapshot digest detects accidental or malicious mutation of the serialized envelope, while the block hash and commit certificate provide consensus authentication. Verification must use the validator set active at the snapshot height. Snapshot sealing alone is not a finality proof, and snapshot import is not yet enabled by this batch.
