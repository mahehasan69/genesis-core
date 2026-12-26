# Durable Governance Store API

Genesis 8.2 exposes governance lifecycle operations directly on the checksummed economic store:

- `SubmitProposal` persists the proposal and returns the deposit debit.
- `CastGovernanceVote` persists one vote using the voting-power snapshot captured at proposal creation.
- `FinalizeGovernanceProposal` persists the final tally/status and returns a deposit refund only for rejected proposals.
- `ActivateGovernanceProposal` persists activation after the timelock and returns the approved payload and deposit credit.

The API uses the immutable governance policy loaded with the economic store. Every operation runs through the store's serialized copy/validate/persist/publish path. Invalid operations do not publish state; persistence failures poison the store until it is reopened.

**Canonical account-ledger boundary:** returned debits/credits are instructions for the application to reconcile with account balances. The sidecar does not atomically commit those account changes with the canonical chain database. Proposal payload activation also does not automatically execute arbitrary parameter changes; the application must validate and apply an allowlisted change through its protocol-upgrade mechanism.

Tests cover submit, voting, finalization, timelock enforcement, activation, restart recovery, and rejected-action immutability.
