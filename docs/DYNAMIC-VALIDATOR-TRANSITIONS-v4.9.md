# Dynamic Validator-Set Transitions — Genesis 4.9

Genesis 4.9 introduces an authenticated validator-set transition format for light-client verification.

## Protocol rule

A block header may include `next_validator_set_fingerprint`. That value is part of the canonical block hash (`GENESIS-BLOCK-v7`), so the block's current validator-set commit certificate authorizes the exact next-set commitment.

The finalized-header bundle may include a transition object:

- `activation_height`: must equal the committed transition header height plus one.
- `previous_validator_set_fingerprint`: must equal the validator set that verified the transition header's commit certificate.
- `next_validator_set_fingerprint`: must equal the fingerprint committed in the header.
- `validators`: the complete proposed validator set, including public keys and voting power.

The light client verifies the header's commit certificate with the currently active validator set, reconstructs and validates the proposed set, checks its fingerprint, and activates it only for the next header. Every subsequent header must carry a valid certificate under the newly active set. A transition without a header commitment, a missing transition payload, an incorrect activation height, an invalid set, or a mismatched fingerprint is rejected.

## CLI

The existing `genesis verify-finality` command accepts transition objects in the finalized-header JSON file. The supplied `--validators` file remains the independently trusted initial validator set. `--validator-fingerprint` can pin that initial set.

## Storage and compatibility

The block header hash domain advances to `GENESIS-BLOCK-v7`. Persistent JSON ledger schema advances to 8 and bbolt schema to 9. Older persisted ledger schemas are rejected rather than silently interpreted under the new header format.

## Security boundaries

This is a proof format and verifier, not yet a complete validator governance system. It does not define who may propose a transition, staking/delegation, unbonding, slashing, validator rewards, governance voting, emergency key replacement, or validator-set update transaction semantics. The current validator set's strict greater-than-two-thirds precommit quorum authorizes the transition commitment. The initial validator set and trusted anchor must still be obtained independently. No validator transition protocol should be used with real funds until the full economic/governance rules and threat model are specified, tested, and externally audited.

## Tests

- Old validator set authorizes a header that commits to the next set.
- The next set must sign the following header.
- Missing, unexpected, wrongly activated, wrong-parent-set, wrong-fingerprint, and tampered validator-list transitions are rejected.
- Header hash changes when the next-set commitment changes.
