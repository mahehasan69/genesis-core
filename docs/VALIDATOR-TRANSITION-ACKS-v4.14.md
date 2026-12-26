# Validator Transition Acknowledgements and Retry — v4.14

## Acknowledgement

After successfully persisting and activating a transition, or applying a catch-up batch, a node sends an authenticated direct acknowledgement containing the transition header height and activated validator-set fingerprint.

A receiver records an acknowledgement only when the message is received from an authenticated connected peer, the acknowledgement height equals its latest locally known transition header height, and the fingerprint equals its currently active validator-set fingerprint.

`TransitionAcknowledgementCount(height)` exposes the number of distinct connected peer identities acknowledged for that exact active transition.

## Retry

`SendValidatorTransitionHistory(peerID, fromHeaderHeight, limit)` sends a bounded, contiguous slice of the application-owned durable transition archive to one authenticated peer. The recipient verifies every record against its active validator set and persists accepted transitions through the configured callback.

## Important limitations

Acknowledgements are transport-level delivery evidence, not commit certificates, validator votes, or proof of correct canonical ledger state. Peer identity may be distinct from consensus validator identity. The service keeps acknowledgement counts in memory; they are not durable across restart. Applications must implement persistent retry scheduling, archive retention, validator identity mapping, and independent ledger reconciliation. This is not sufficient for public launch by itself.
