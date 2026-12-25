# Genesis 1.5 — Embedded Storage Engine

## Summary

Genesis 1.5 introduces an embedded key-value storage backend using bbolt. The existing JSON `PersistentLedger` remains available for compatibility and experiments. The new `BoltLedger` stores canonical data in separate buckets and commits each block batch through one database transaction.

## Database layout

- `meta`: schema version, genesis allocations, canonical height, account state root.
- `blocks`: canonical blocks keyed by 8-byte big-endian block height.
- `accounts`: current account balance and nonce records keyed by account identifier.
- `transactions`: transaction ID to block height / transaction index mapping.

## Atomic commit

`BoltLedger.ApplyBlocks` first applies the complete candidate batch to a private in-memory ledger copy. It then writes block records, transaction indexes, the account snapshot, and canonical metadata inside one bbolt write transaction. The in-memory canonical state is published only after the database transaction succeeds.

A failed database update poisons the live instance. Reopen the database and validate recovery before continuing; do not keep processing from potentially stale memory.

## Recovery and integrity

On open, Genesis:
1. Checks the database schema and configured genesis allocations.
2. Reads blocks in height order and replays them through the normal ledger validation rules.
3. Checks the stored canonical height and state root.
4. Verifies the account bucket against replayed account state.
5. Verifies every transaction index entry against canonical block contents.
6. Rejects gaps, malformed records, unknown schema versions, inconsistent indexes, or mismatched genesis configuration.

The database file is created with restrictive file permissions, and the parent directory is created with restrictive permissions when possible.

## APIs

- `core.OpenBoltLedger(path, genesisAllocations)`
- `(*core.BoltLedger).ApplyBlock(block)`
- `(*core.BoltLedger).ApplyBlocks(blocks)`
- `Account`, `Blocks`, `Height`, `StateRoot`
- `BlockByHeight`, `BlocksRange`, `TransactionByID`
- `Close`
- `core.LedgerStore`: common interface accepted by the P2P sync service

## Compatibility

The P2P service now accepts the `core.LedgerStore` interface, so existing JSON-backed ledgers and the new bbolt-backed ledger can both serve and receive synchronized block batches.

## Limitations

- This is a single-process embedded database. Do not open the same database file from multiple Genesis processes.
- Account records are rewritten as a complete snapshot for each committed batch; a future optimization can update only changed accounts.
- Canonical block history is retained in full; pruning and archival policies are not implemented.
- The database schema is versioned, but an online migration framework is not yet implemented.
- The ledger still uses the current prototype transaction and state model. There is no Merkle state trie, proof system, fee market, or production consensus finality.
- bbolt is an established storage dependency, not a replacement for protocol design, threat modeling, backups, or independent security review.

Genesis 1.5 remains experimental and is not suitable for production assets or a public mainnet.
