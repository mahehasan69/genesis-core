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
- Carry commit certificates and validator-set transition proofs alongside synchronized block batches.
- Verify each synchronized block's certificate against the historical validator set before canonical application.
- Persist sync cursors and resume interrupted transfers without skipping or duplicating heights.
- Connect certificate-gated fork choice to a transactional canonical ledger reorganization that cannot cross finality.
- Verify snapshots against authenticated state roots and exercise deep offline recovery.

## Required tests

- Competing tips, conflicting finalized certificates, invalid ancestor, missing blocks, stale peers, deep offline recovery, interrupted batches, invalid snapshots, and reorganization rollback/replay.
- Multiple independent nodes converge to the same finalized tip and state root.
- No canonical mutation occurs before the entire batch's certificates and state transitions have been verified.

## Safety boundary

The current fork-choice selector is a decision primitive; it does not mutate a ledger. The current P2P block batch transport is not yet sufficient evidence of finality by itself. Do not expose it as trustless synchronization or use it to reorganize canonical state until the remaining acceptance items above are implemented and tested.
