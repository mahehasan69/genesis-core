# Genesis 4.3 — Transaction Merkle Inclusion Proofs

Genesis 4.3 adds ordered transaction Merkle trees to block commitments and exposes compact transaction inclusion proofs.

## Block commitment

Each block header now commits to:

- Transaction count.
- A deterministic Merkle root over ordered transaction IDs.
- Existing height, parent hash, timestamp, producer identity, base fee and genesis state root fields.

The block hash uses the versioned `GENESIS-BLOCK-v4` domain. Genesis identity commits to the transaction Merkle scheme. Persistent JSON and bbolt schema versions were advanced because the canonical block hash format changed.

## Proofs

A transaction proof contains the transaction ID, leaf index, total leaf count and ordered sibling path. The node API exposes `GET /block-header?height=<n>` for compact headers and `GET /transaction-proof?id=<transaction-id>` for a proof plus its committing header.

`VerifyTransactionProof` checks the header hash, transaction root, leaf, sibling direction, tree depth and odd-tail duplication. The CLI command verifies the proof locally:

```sh
genesis block-header --height 12
genesis tx-proof --id <transaction-id>
genesis tx-proof --id <transaction-id> --block-hash <trusted-block-hash>
```

The optional trusted block hash anchors the proof to a block hash obtained independently. Without it, the CLI verifies consistency against the header returned by the same node, not consensus finality.

## Tests

- Inclusion proofs verify for odd and even transaction counts.
- Empty transaction roots are deterministic.
- Modified transaction IDs, sibling paths, roots and block hashes are rejected.
- API returns a proof that verifies against its block header.
- CLI verifies a trusted block hash and rejects tampered proofs.

Run:

```sh
go test ./core -run 'TransactionMerkle|TransactionProof' -count=1 -v
go test ./nodeapp ./cmd/genesis -count=1
go test ./...
go test -race ./...
go vet ./...
```

## Scope

This provides transaction inclusion proofs, not transaction non-inclusion proofs, receipt proofs, validator-set proofs, block-header light-client verification or consensus finality verification. Those remain separate protocol milestones.

The block header was subsequently extended with a domain-separated `EconomicStateRoot` commitment. The v8 block hash commits this root alongside transaction and receipt roots. Current canonical execution carries forward the empty economic-state root and rejects unexecuted changes; see [Economic Framework v6.0](ECONOMIC-FRAMEWORK-v6.0.md).
