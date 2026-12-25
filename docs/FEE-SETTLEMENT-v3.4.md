# Genesis 3.4 — Deterministic Fee Settlement

Genesis 3.4 moves fees from admission-only metadata into canonical state execution.

## Protocol schedule

The initial chain-wide fee policy is deterministic:

- Base fee: 1 smallest accounting unit per resource unit.
- Maximum fee cap: 1,000,000 per resource unit.
- Maximum priority tip: 100,000 per resource unit.
- Maximum total fee cap per transaction: 1,000,000,000.
- Chain-aware ledgers require chain-bound transaction version 2.

This is a fixed initial protocol schedule, not a dynamic EIP-1559-style adjustment mechanism. Fee governance and parameter upgrades are future work.

## Settlement

For each accepted transaction:

1. Resource units are calculated deterministically.
2. The fee quote is checked against the protocol policy and signed fee cap.
3. Sender pays transfer amount plus the effective fee.
4. Base fee is removed from account balances (burned).
5. Priority tip is credited to the block's committed producer public key.
6. Nonce, transfer, fee and receipt changes are applied atomically with the block.

Self-transfers do not debit the transfer amount, but still pay fees and advance the nonce. All arithmetic is overflow-checked. A transaction with insufficient funds for amount plus fee is rejected before any state is published.

## Block commitment

Blocks commit to the producer public key and base fee in the block hash. Chain-aware ledgers reject a block whose base fee differs from the configured protocol schedule. The producer key is required when a nonzero priority fee is paid.

## Receipts and summaries

Receipts now report total fee charged, base fee burned and priority fee paid. Execution summaries aggregate those values. Persistent JSON and bbolt recovery replay every block through the same fee-aware state transition; storage schema versions were advanced because block hashes and execution rules changed.

## Tests

- Exact sender debit, recipient credit, proposer tip and burned base fee.
- Self-transfer behavior and insufficient-funds rejection.
- Wrong block base fee rejected atomically.
- Overflow guards for recipient and producer credits.
- Fee receipts and summaries.
- Persistent JSON and bbolt restart/replay.

Run:

```sh
go test ./core -run FeeSettlement -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Scope

The fixed fee schedule is now charged and settled in the ledger. This is not yet a complete economic model: there is no issuance, staking, validator reward distribution, slashing, dynamic base-fee adjustment, governance-controlled parameter upgrade or monetary supply proof. Do not use real funds or treat the network as mainnet-ready.
