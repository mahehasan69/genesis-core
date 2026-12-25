# Network & Consensus Hardening v0.9

Genesis 0.9 is an experimental hardening increment, not a production security certification.

## Changes

- The round engine verifies a prevote against the active proposal before recording it in the per-validator vote index. Invalid traffic therefore cannot reserve a validator's vote slot or create false equivocation evidence.
- Valid vote records are copied before retention to avoid callers mutating consensus evidence through shared byte slices.
- A consensus proposal received over P2P must be signed by the same public key as the authenticated transport peer.
- A consensus vote received over P2P must be signed by the same public key as the authenticated transport peer.
- Local proposal and vote broadcasts enforce the same identity match. A non-validator transport node cannot relay a validator's signed message as though it originated locally.
- Block-batch synchronization requires an application-provided sync anchor: the next expected height and its parent hash.
- The entire batch is checked for sequential heights, parent linkage, and block hashes before the application callback is invoked for any block.

## Application contract

The application must provide `SyncAnchor` from its currently accepted local chain state. It must also make `ApplySyncedBlock` perform full state-transition validation (transaction signatures, account balances/nonces, chain rules, and durable storage). The P2P layer only checks batch ancestry and block hashes; it does not establish that a branch is canonical or safe to finalize.

Validator membership and role management remain static and externally configured. Transport identity binding is not a substitute for validator-set transitions, stake accounting, peer admission policy, or Sybil resistance.

## Not implemented

- Automatic consensus write-ahead logging and complete recovery of in-flight proposals, votes, and locks
- Persistent equivocation evidence
- Fork choice, canonical-chain selection, and safe reorganization
- Authenticated block-sync request correlation and targeted peer responses
- Dynamic peer discovery, TLS, rate limiting, quotas, and production network defenses
- Formal safety/liveness proof or independent security audit

Do not use this prototype to secure real assets.
