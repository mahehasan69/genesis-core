> Historical milestone note: Genesis 8.5 later added canonical block reward issuance. This document describes the original pre-issuance accounting model; use [Canonical Validator Rewards v8.5](CANONICAL-VALIDATOR-REWARDS-v8.5.md) for current supply rules.

# Genesis 3.5 — Supply Accounting and Monetary Invariant

Genesis 3.5 adds explicit supply accounting over the canonical ledger.

## Reported values

- Initial supply: sum of all genesis allocations.
- Circulating supply: sum of all current account balances.
- Burned supply: cumulative base fees recorded in canonical transaction receipts.
- Minted supply: currently zero; issuance is not implemented.
- Invariant status: whether circulating + burned equals initial + minted.

## Verification model

Supply is calculated from replayed canonical accounts and receipts rather than trusting a separately mutable counter. Persistent JSON and bbolt backends reconstruct the same receipts from block history. The `/supply` operator API exposes the summary, accompanied by an invariant-valid flag.

Genesis configuration hashing rejects initial allocations whose total overflows the protocol's uint64 accounting range.

## Tests

- Initial supply equals genesis allocations.
- A committed transfer changes ownership but not total circulating supply.
- Base fee burns reduce circulating supply and increase burned supply by the same amount.
- Priority tips are transfers to the producer, not issuance.
- Genesis allocation overflow is rejected.
- The operator API returns the invariant summary.

Run:

```sh
go test ./core -run 'Supply|GenesisRejectsOverflowing' -count=1 -v
go test ./nodeapp -run Supply -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Scope

There is no token issuance, validator inflation, staking escrow, delegation, slashing or governance yet. This accounting model intentionally reports zero minted supply; reward policy must be designed before any issuance is enabled.
