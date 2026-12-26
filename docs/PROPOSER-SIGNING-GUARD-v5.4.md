# Durable Proposer Signing Guard — v5.4

## Protection

The validator signer journal now reserves a proposal-signing decision by height and round. Before a signature is returned to the caller, the signer canonicalizes the proposal, hashes the exact signing payload, appends the decision to its private journal, and fsyncs it. An exact retry can reproduce the deterministic Ed25519 signature; any different proposal payload for the same height and round is rejected with `ErrDoubleSign`.

The guard is used by `Driver.Propose` and `Driver.ProposeWithValidRound`, so ordinary local proposer operation cannot accidentally sign a second proposal after a restart. The journal uses a dedicated proposal step, separate from prevote, precommit, and timeout decisions.

## Recovery and testing

Journal recovery recognizes proposal decisions and rebuilds the per-height/round decision index. Tests cover exact retries after restart, conflicting block proposals, and invalid proposals that must not reserve a signing slot.

## Limits

This protects honest local key usage only when the application routes signing through `SignerGuard`. It cannot prevent a malicious validator from using the raw private key outside the guard. Peers still need to verify and archive equivocation evidence. The signer journal is local experimental storage, not an HSM or production key-management system.
