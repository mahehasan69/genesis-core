> Historical milestone note: this document describes the application-side economic store. Canonical staking execution is documented in [v8.4](CANONICAL-STAKING-EXECUTION-v8.4.md), and canonical validator rewards in [v8.5](CANONICAL-VALIDATOR-REWARDS-v8.5.md). Governance remains application-side.

# Durable Economic Block Transitions

The economic sidecar store now exposes `Store.ApplyBlock` as a single entry point for a height-ordered staking and reward transition.

The method:
- applies the block's staking operations to a private state copy;
- advances the staking-state height exactly once;
- calculates configured validator rewards against the supplied validator shares;
- persists staking and governance state together through the store's checksummed, atomic replacement path;
- publishes the new state only after persistence succeeds; and
- returns liquid-account debits and credits for the caller to reconcile.

The caller must still apply the returned balance changes as part of the same canonical ledger/block commit. The economic store is not itself the canonical ledger, and this method does not provide cross-database atomicity. Applications must not acknowledge a canonical block until both account balances and economic state are durably reconciled. The current implementation remains an experimental application-layer integration.

Run:

```sh
go test ./economics -run TestEconomicStoreApplyBlockAdvancesAndRecoversCanonicalStakingState -count=1
go test ./economics -race
go test ./...
go test -race ./...
go vet ./...
```
