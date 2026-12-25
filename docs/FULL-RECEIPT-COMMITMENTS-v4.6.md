# Full Receipt Commitments — Genesis 4.6

Genesis 4.6 commits the complete deterministic execution receipt to each block header's receipt Merkle root. The canonical leaf encoding is domain-separated and length-prefixes all strings and uses fixed-width big-endian integers. It commits transaction ID, block height/index, status/code, sender/recipient, amount, resource units, sender and recipient balances before/after, total fee, base-fee burn, and priority fee paid.

## Block production and validation

The block producer executes the candidate against its current ledger view and includes the resulting ordered receipt records in the block body before calculating the block hash. Validators independently execute every transaction and compare each supplied receipt field with the locally computed result. A mismatch rejects the block before canonical state is published. Chain-bound ledgers require a complete receipt list; the unbound legacy in-memory test ledger retains a compatibility path for old hand-built blocks.

## Proof interface

`GET /receipt-proof?id=<transaction-id>` returns the full receipt and Merkle proof. `genesis receipt-proof --id <transaction-id> [--block-hash <trusted-block-hash>]` verifies every committed receipt field against the header. A trusted block hash is still required from a trusted consensus/finality source; a self-consistent header alone does not establish canonicality.

## Compatibility and security

The block hash domain advanced to `GENESIS-BLOCK-v6`, genesis configuration fingerprint to `GENESIS-GENESIS-CONFIG-v7`, JSON ledger schema to 7, and bbolt schema to 8. Earlier experimental databases and networks are intentionally incompatible; create a fresh database and regenerate the local genesis configuration for this protocol version.

This is a deterministic execution commitment, not a proof of consensus finality. Validator signatures/quorum certificates and a secure trusted-header light client remain separate work. Receipt proofs establish the complete receipt contents only relative to a trusted block header.

## Tests

- Full-field receipt proof verification and mutations of every committed field.
- Producer-generated receipts compared against independently recomputed ledger receipts.
- Forged receipt body rejected without state publication.
- Persistent and bbolt recovery replay full receipt commitments.
- CLI/API proof tests, race detector, and static analysis.
