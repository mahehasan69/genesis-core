# Genesis 3.7 — Fee-Aware Mempool Admission

Genesis 3.7 makes the transaction pool enforce the same fee policy used by block execution.

## Admission rules

- Only chain-bound transaction version 2 is admitted to a chain-aware runtime pool.
- The transaction chain ID must exactly match the node configuration.
- Signatures and transaction fields are verified.
- Fee cap must cover the active base fee.
- Fee cap, priority tip and maximum total fee must remain within protocol limits.
- Persisted pool entries are revalidated against the same rules during restart.

This prevents transactions that cannot pass canonical fee validation from occupying the runtime mempool. Candidate selection and final block execution still independently recheck the fee policy.

## Fee quote endpoint

`POST /fee-quote` accepts a signed transaction JSON object and returns resource units, base fee, fee cap, tip, effective rate, maximum fee and estimated fee. It rejects wrong-chain and underpriced transactions. `GET /fees` exposes the active policy.

## Tests

- Valid signed transaction receives a deterministic quote.
- Fee cap below base fee is rejected.
- Runtime integration exercises chain-bound fee-aware submission.
- Pool recovery revalidates persisted transactions.

Run:

```sh
go test ./nodeapp -run 'Fee|Runtime' -count=1 -v
go test ./mempool -count=1
go test ./...
go test -race ./...
go vet ./...
```

## Scope

The fee policy is a fixed protocol constant in this release. Governance, dynamic fee adjustment, parameter upgrades and wallet-side fee estimation libraries remain future work.
