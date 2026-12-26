# Genesis 8.6 — Canonical Governance Transactions

Governance proposals and voting now execute as deterministic transactions in the
canonical economic state machine. The proposal registry, voting-power
snapshots, weighted votes, lifecycle status, and deposit settlement are
committed by the economic state root in each block header.

## Transaction types

- `ActionSubmitProposal`: a chain-bound governance transaction signed by the
  proposer. The transaction commits the payload bytes and deposit. Payloads are
  limited to 64 KiB. The recipient field must identify the proposer.
- `ActionVote`: a chain-bound governance transaction signed by the voter. The
  recipient field carries the 32-byte proposal ID and the amount field carries
  the vote option (yes, no, abstain).

Both types use a separate versioned signing domain, so payload bytes, chain ID,
action, recipient, deposit/vote option, nonce, and fee fields are signed.

## Deterministic lifecycle

- Proposal creation snapshots bonded voting power after the block's staking
  operations. Only accounts in that snapshot may vote on the proposal.
- Voting windows and activation timelocks are derived from genesis policy.
- Duplicate votes, votes outside the window, unknown proposals, invalid
  deposits, and invalid vote options reject the entire block.
- Once the voting window has ended, the next block deterministically finalizes
  the tally using the snapshotted bonded power.
- Rejected proposals receive their deposit refund at finalization.
- Passed proposals retain the deposit until the committed activation height;
  activation changes proposal status and returns the deposit.
- Proposal payloads, snapshots, votes, tally status, and lifecycle heights are
  included in the governance root, which is itself included in the economic
  state root committed by the block header.

## Persistence and compatibility

The JSON ledger schema is version 13 and the bbolt schema is version 14.
Genesis fingerprints use the v8 domain and commit the governance state format.
Older databases are rejected instead of being silently interpreted under the
new state commitment rules.

## Important protocol boundary

A passed proposal's payload is recorded and its activation is finalized in
canonical state, but this milestone does not execute arbitrary payload bytes as
a protocol upgrade. A future protocol-upgrade allowlist and deterministic
parameter migration mechanism must validate and apply approved payloads. The
existing application-side governance store remains available for compatibility;
the canonical ledger is the authoritative source for block-committed proposals
and votes.

Governance voting power is based on bonded stake, not liquid account balance.
Proposal deposits are debited and refunded in the same canonical account
transition as the governance state update.

## Operator CLI

- Submit: `genesis proposal --payload "parameter=value"` (the node supplies the genesis-required deposit; `--deposit` can override it)
- Vote: `genesis vote --proposal-id <64-char-hex> --option yes|no|abstain`

Both commands use the encrypted wallet, fetch the next nonce and fee quote,
check liquid balance, and submit the signed transaction to the node. The
proposal ID is the SHA-256 hash of the exact UTF-8 payload bytes.

Genesis remains experimental. Do not use real funds.
