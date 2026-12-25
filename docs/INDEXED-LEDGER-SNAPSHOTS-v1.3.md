# Genesis 1.3 — Indexed Ledger & Verified Snapshots

## Added capabilities

The persistent ledger now rebuilds in-memory indexes during open/recovery and after each successful block application:

- Block height to canonical-history position.
- Transaction ID to block height and transaction position.

Public read APIs:

- `Height()` and `StateRoot()`.
- `BlockByHeight(height)`.
- `BlocksRange(from, to)`, inclusive and limited to 1,000 blocks.
- `TransactionByID(id)`, returning a defensive transaction copy and its location.

Snapshot APIs:

- `ExportSnapshot(path)` writes a standalone checksummed ledger image using the same temporary-file, fsync, atomic-rename procedure as the ledger.
- `ImportSnapshot(snapshotPath, destination, genesis)` validates checksum, schema, genesis identity, block ancestry, every transaction, and replayed state root before creating a new ledger. It refuses to overwrite an existing destination.

## Recovery and synchronization model

Indexes are derived data: they are not trusted from disk. Recovery reconstructs them from the validated canonical history. This prevents a corrupted or stale index from silently redirecting a query.

Snapshots contain the complete block history and genesis allocations, not only a claimed account balance. Import replays the history and independently computes the resulting account state root.

The existing P2P block-batch interface can be connected by applications to `BlocksRange` and `ApplyBlock` callbacks. This milestone does not automatically connect a snapshot transfer protocol to P2P, select a canonical fork, or establish peer trust.

## Limitations

- Indexes are in-memory and rebuilt on restart; they are not a separate database index.
- Transaction lookup is O(1) average after index construction, but index construction is O(total transactions).
- Every block still rewrites the complete JSON history. This is not a scalable storage engine.
- Snapshot files are checksummed, not signed or authenticated. A malicious party able to replace a snapshot and recompute its checksum can construct a different valid history for the same genesis.
- Snapshot import requires the operator to supply the expected genesis allocations.
- No Merkle proofs, incremental state sync, pruning, fork choice, rollback/reorganization, or automatic P2P snapshot exchange is included.
- Snapshot and consensus state remain separate files. Applications must reconcile the canonical ledger tip with durable consensus commit state before resuming validator duties.

Genesis remains experimental and must not be used to hold real assets.
