# Genesis 8.9 — Canonical stake-derived validator-set commitments

## Consensus rule

When a candidate block's canonical post-execution economic state contains at least one eligible validator, the block header's `next_validator_set_fingerprint` must exactly equal the deterministic validator set derived from that state.

The derivation uses the existing economic policy and selection rules:

- jailed validators are excluded until a valid unjail transition is committed;
- validators below the configured minimum self-bond are ineligible;
- the configured maximum validator count and power cap are applied;
- total bonded stake determines ordering, with public-key byte order as the deterministic tie-breaker;
- the resulting public keys and voting power are fingerprinted by the canonical validator-set fingerprint function.

This rule is enforced during canonical ledger block application, not only by the honest block producer. A proposer that bypasses the producer and constructs a block directly cannot commit a forged or omitted validator-set fingerprint when eligible staking state exists.

## bbolt and JSON parity

Both ledger backends expose the same read-only `ValidatorSetForTransactions` preview. The bbolt implementation applies the same availability and locking rules as its other preview methods and delegates to the canonical in-memory transition logic.

## Tests

Coverage includes:
- automatic fingerprint generation from canonical self-bond;
- exclusion of jailed validators from the derived set;
- rejection of omitted and forged fingerprints without mutating canonical state;
- successful acceptance of the correctly committed set;
- bbolt preview parity before and after canonical block commit.

Run:

```sh
go build ./cmd/genesis
go test ./...
go test -race ./...
go vet ./...
```

## Security boundary

This validates the block's committed next-set fingerprint against canonical staking state. It does not itself create a transition certificate, prove validator-set activation on every peer, implement staking governance, or establish Byzantine safety. The existing transition protocol must still verify the complete validator list, old-set commit certificate, exact activation height, durable local handoff, and peer catch-up. Independent adversarial testing and external security review remain mandatory before any public launch.
