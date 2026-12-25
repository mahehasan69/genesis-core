# Genesis 4.1 — Merkle Account State and Membership Proofs

Genesis 4.1 replaces the flat account-state digest with a deterministic binary Merkle tree and adds account membership proofs.

## Merkle construction

- Account IDs are sorted lexicographically before leaf creation.
- Each leaf commits to a domain tag, account ID length and bytes, balance and nonce.
- Each internal node commits to a separate node domain tag and its ordered left/right child hashes.
- An odd final node is paired with itself.
- An empty account set has a dedicated deterministic empty-root hash.
- The resulting root is used by the genesis block, canonical ledger state root, snapshots and peer synchronization checks.

## Membership proofs

`Ledger.AccountProof` returns the account, leaf index, total leaf count and ordered sibling path. Each sibling includes its hash and left/right position. `VerifyAccountProof` checks the root, index, expected proof depth, sibling direction, odd-tail duplication and account leaf data.

The loopback API exposes `GET /account-proof?address=<public-key-hex>`, returning the state root and proof. Proofs are membership proofs only; a non-existent account returns not found. A separate non-membership proof format is not implemented.

## Compatibility

This changes canonical state roots and block hashes. The genesis fingerprint domain was advanced to commit to the Merkle account-state scheme. Persistent JSON and bbolt schema versions were advanced; old experimental databases require a deliberate reset or migration and will not be silently opened under the new schema.

## Tests

- Every account proof verifies, including odd-sized trees.
- Modified balances, sibling hashes and missing accounts are rejected.
- Empty state roots are deterministic.
- Proofs verify after persistent JSON and bbolt restart.
- The API returns a proof that independently verifies against its reported state root.

Run:

```sh
go test ./core -run 'Merkle|AccountProof' -count=1 -v
go test ./nodeapp -run 'ReadOnlyChainQuery' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Scope

The Merkle root is a binary SHA-256 commitment over account leaves. It is not a sparse Merkle tree, does not yet support efficient non-membership proofs or stateless execution, and does not replace external security review.
