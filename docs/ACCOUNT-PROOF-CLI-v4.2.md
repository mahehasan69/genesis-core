# Genesis 4.2 — Client-Side Account Proof Verification

Genesis 4.2 adds a CLI proof command that verifies account membership against the node's Merkle account-state root.

## Usage

```sh
genesis proof --address <account-public-key-hex>
genesis proof --address <account-public-key-hex> --root <trusted-state-root-hex>
```

The command requests `/account-proof`, validates the returned Merkle path locally, and prints the proof only after verification succeeds. When `--root` is supplied, the returned root must also match that trusted 32-byte hash.

Without `--root`, the command verifies internal consistency against the root reported by the same node. This detects malformed or inconsistent proofs but does not protect against a malicious node that invents both a root and a proof. A future light client must obtain the trusted root from a verified block header and consensus proof.

## Tests

- A valid account proof is accepted.
- A modified account balance or proof path is rejected.
- A root that differs from the supplied trusted root is rejected.
- Malformed address and root values are rejected before querying.

Run:

```sh
go test ./cmd/genesis -run 'AccountProof|OperatorQuery' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Scope

This is a membership-proof verifier, not a complete light client. It does not verify block headers, validator signatures, consensus finality, non-membership or transaction inclusion proofs yet.
