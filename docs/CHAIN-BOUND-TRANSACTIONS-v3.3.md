# Genesis 3.3 — Chain-Bound Transactions

Genesis 3.3 adds transaction version 2, whose signature commits to an explicit chain identifier.

## Signing domain

Version-2 signing bytes include the `GENESIS-TX-v2` domain, version, chain ID, fee cap, tip, sender, recipient, amount, and nonce. The same transaction fields signed for two different chain IDs produce different signatures and transaction IDs.

Legacy version 0 and fee-aware version 1 remain available for unbound development ledgers. Chain-aware ledgers reject both and accept only version-2 transactions whose chain ID matches the ledger.

## Enforcement points

- In-memory: `NewLedgerForChain`.
- Persistent JSON: `OpenPersistentLedgerForChain`; chain ID is stored and checked during recovery and snapshot import.
- bbolt: `OpenBoltLedgerForChain`; chain ID is stored in metadata and checked during recovery.
- Runtime: mempool admission and block production require the configured chain ID.
- CLI: `genesis transfer` supports `--chain-id`, `--fee-cap`, and `--tip`.

Persistent JSON schema and bbolt schema versions were incremented. Existing experimental databases require deliberate migration.

## Tests

- A transaction signed for chain B cannot be applied to chain A.
- The same transaction signed for different chains has different IDs.
- Persistent JSON and bbolt databases reject opening under another chain ID.
- The runtime integration test submits a chain-bound transaction and synchronizes the resulting block.

Run:

```sh
go test ./core -run ChainBound -count=1 -v
go test ./nodeapp ./p2p -count=1
go test ./...
go test -race ./...
go vet ./...
```

## Important limitation

Version 2 prevents cross-chain transaction replay. Fee cap and tip are still validated and used for admission/ordering; this milestone does not yet debit fees, burn base fees, or credit proposer rewards. A complete fee settlement and tokenomics design remains outstanding.
