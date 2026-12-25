# Genesis 1.6 — Deterministic Execution & Receipts

## Scope

Genesis 1.6 adds a deterministic execution record for every transaction in an accepted canonical block. It preserves the existing rule that a transaction failing signature, nonce, balance, overflow, or structural validation invalidates the entire block. Failed blocks publish neither state changes nor receipts.

## Execution model

Transactions execute in the order committed by the block. Each transaction is verified and applied against a private candidate account-state copy. Only after every transaction succeeds are the account state, receipts, and block history published together.

Receipt status is currently always success for canonical transactions. This is deliberate: invalid transactions are block-invalidating errors, not included failed executions. The failed_count field is reserved for a future protocol version that explicitly defines included-but-failed transaction semantics.

## Deterministic resource units

The prototype uses protocol-defined integer units, never wall-clock time: base execution 10 units; signature verification 50; ordinary transfer 20; self-transfer 5. These are deterministic accounting estimates, not CPU measurements, gas fees, or a fee market. A self-transfer advances the sender nonce but leaves its balance unchanged.

## Receipts and summaries

Each receipt records transaction ID, block height and index, result code, sender/recipient, amount, resource units, and account balances before and after execution. The receipt commitment is a domain-separated SHA-256 hash over ordered transaction IDs and result codes. It is a flat deterministic commitment, not a Merkle tree or proof system.

Execution summaries report transaction/success/failure counts, total resource units, actual value transferred (self-transfers excluded), block hash, and receipt commitment.

## Storage and APIs

- Ledger.ReceiptByTxID, ReceiptsByBlock, ExecutionSummary
- Same query methods on PersistentLedger and BoltLedger
- LedgerStore exposes the receipt query surface
- JSON storage reconstructs receipts by replaying canonical blocks.
- bbolt stores receipts in a dedicated receipts bucket and verifies every record against replayed execution on recovery.
- bbolt schema version is incremented to 2; older schema databases are rejected rather than silently interpreted under the new layout.

## Limitations

- Receipts are derived from the current simple account-transfer model; there are no smart contracts, logs, events, fees, gas prices, or failed included transactions.
- Resource units are fixed protocol accounting constants, not calibrated compute metering.
- Receipt commitment is not a Merkle root and does not support inclusion proofs.
- No receipt pruning or archival policy exists.
- This milestone is experimental and requires testing, protocol review, and independent security review before any public testnet or real-value use.
