# Genesis 1.2 — Persistent Canonical Ledger

## Scope

Genesis 1.2 introduces an opt-in persistent ledger implementation in package `core`. It stores the configured genesis allocations and complete canonical block history in a checksummed JSON envelope. Account balances and nonces are reconstructed by replaying the stored blocks through the same transaction and ancestry validation used by the in-memory ledger.

## API

- `OpenPersistentLedger(path, genesisAllocations)` creates or recovers a ledger.
- `ApplyBlock(block)` validates a candidate against a private ledger copy, persists the resulting complete history, and only then publishes it in memory.
- `Account(id)` returns the reconstructed account value.
- `Blocks()` returns defensive copies of the canonical history.
- `Ledger.StateRoot()` produces a deterministic SHA-256 commitment to sorted account identifiers, balances, and nonces.

## Recovery and failure behavior

The file envelope contains a SHA-256 checksum. Recovery rejects malformed JSON, unknown fields, trailing data, checksum mismatch, wrong genesis allocations, invalid genesis, broken ancestry, invalid transactions, and a replayed state root that does not match the stored root.

Writes use a temporary file in the target directory, mode 0600, file synchronization, atomic rename, and directory synchronization. A failed persistence operation does not publish the candidate ledger in memory. The live instance becomes unavailable after a write error because an error after rename can leave disk in an ambiguous but potentially newer state; reopen and validate before continuing.

## Important limitations

- This is a simple full-history JSON store, not a scalable database engine.
- Every block application rewrites the complete history; write cost grows with chain length.
- No pruning, indexing, concurrent multi-process writer lock, authenticated snapshots, or incremental state database exists.
- SHA-256 checksums and state roots detect accidental corruption, not malicious rollback or forged history by an attacker able to rewrite the file and recompute hashes.
- The persistent ledger and durable consensus engine are separate files. There is no atomic cross-file transaction. Applications must compare the committed consensus height/hash with the canonical ledger tip before validator duties resume.
- State root is a flat account-state digest, not a Merkle tree and not a consensus commitment included in block headers.

This milestone is an experimental local persistence layer, not production storage and not safe for real assets.
