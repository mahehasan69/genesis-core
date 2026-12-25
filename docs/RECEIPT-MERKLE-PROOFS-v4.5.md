# Receipt Merkle Proofs — Genesis 4.5

Genesis blocks now commit a deterministic receipt Merkle root in each block header. The root is domain-separated and ordered by transaction index. The committed receipt leaf currently contains the transaction ID and deterministic execution code (APPLIED or SELF_TRANSFER).

## Verify a receipt

The node exposes:

```http
GET /receipt-proof?id=<64-character-transaction-id>
```

The response contains the block header, full locally stored/replayed receipt, and Merkle inclusion proof. The CLI verifies the proof against the header and can optionally pin the block hash:

```sh
genesis receipt-proof --id <transaction-id> --block-hash <trusted-block-hash>
```

## Security boundary

This first receipt proof version authenticates **transaction identity and execution code**, not every monetary/detail field in the full receipt JSON. The full receipt is deterministically reconstructed and validated by ledger replay, but its balance-before/after and fee fields are not yet part of the Merkle leaf. Do not treat those uncommitted fields as independently proven by this proof. A subsequent receipt-commitment upgrade must commit a canonical encoding of every receipt field before full receipt-field proofs can be claimed.

The receipt root is included in the block-header hash. The block hash domain advanced to GENESIS-BLOCK-v5, genesis fingerprint domain to GENESIS-GENESIS-CONFIG-v6, JSON ledger schema to 6, and bbolt schema to 7. Existing experimental databases/configurations using the earlier header format are intentionally rejected; create a fresh local testnet database/config for this protocol version.

## Tests

- Odd/even tree paths and deterministic self-transfer status.
- Tampered code and index rejection.
- Genesis empty receipt-root commitment.
- API response and local CLI verification, including trusted block-hash mismatch.
- Existing unit, race, and static-analysis suites run in CI.
