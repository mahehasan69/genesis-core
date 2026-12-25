# Genesis 3.1 — Genesis Block State Commitment

Genesis 3.1 embeds the initial account-state commitment in the genesis block header.

## Header rule

The genesis block carries `GenesisStateRoot`, computed from the complete initial account map using the canonical account-state root function. The genesis block hash commits to this root under the domain `GENESIS-STATE-ROOT-v1`.

Non-genesis block hashing remains unchanged and non-genesis blocks must not carry a genesis state root. A height-zero block without the state commitment, or a non-genesis block with one, fails hash verification.

This means two ledgers with different initial allocations no longer share the same genesis block hash, even outside the runtime P2P handshake.

## Tests

- Genesis block root equals the initial ledger state root.
- Different initial allocations produce different genesis block hashes.
- Genesis block hash verification checks the committed root.
- Existing persistent JSON and bbolt recovery tests replay and verify the updated genesis block.

Run:

```sh
go test ./core -run Genesis -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Compatibility

The genesis block hash changes for existing ledgers. Existing experimental database files created with the earlier empty genesis header will fail strict recovery and must not be silently reused. Back up data before any deliberate migration.

## Safety boundary

This binds the initial state to the genesis header. It does not provide Merkle proofs, light-client verification, validator-set commitments, or a production genesis ceremony.
