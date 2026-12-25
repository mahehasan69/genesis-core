# Local Block Storage v0.1

The prototype stores one JSON-encoded block per line in an append-only file.

## Guarantees in this prototype

- Store creation refuses to overwrite an existing path.
- The genesis record must be height zero, have no parent, contain no transactions, and have a valid block hash.
- Every later record must increment height by one and reference the previous block hash.
- Block hashes and transaction signatures are rechecked when loading.
- Each append is followed by a file sync before the in-memory tip is advanced.
- A malformed, truncated, or invalid record prevents the store from opening.

## Limitations

This is a development archive, not production-grade database storage. It has no snapshots, pruning, compaction, database indexes, cross-process locking, or recovery from a partially written final line. A partial final record is rejected rather than silently discarded. The store persists blocks only; it does not yet persist or reconstruct account state, and it is not connected to a consensus or P2P engine.

Do not use this format for a public network or real funds without further design, adversarial testing, and independent security review.
