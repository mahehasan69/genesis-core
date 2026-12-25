# Genesis 3.2 — Initial Validator Set Commitment

Genesis 3.2 extends the canonical genesis fingerprint to include the initial validator set.

## Canonical validator commitment

The fingerprint now commits to:

- Chain identifier.
- Canonically sorted initial account allocations and balances.
- Canonically sorted Ed25519 validator public keys and voting power.

The helper rejects malformed keys, zero voting power, duplicate validators, and total voting-power overflow. Validator ordering does not affect the fingerprint, but any membership or power change does.

Non-development node configurations are rejected unless at least one initial validator is configured. Development mode may omit validators for isolated local testing. Node configuration stores the initial validator set under `genesis_validators`. `Init`, `Load`, and `Runtime.Open` recompute the complete fingerprint. The CLI accepts comma-separated `--validators` public keys and a common `--validator-power` value.

## Scope and important limitation

This commits the intended initial validator set to the network identity. The current node runtime does not yet automatically instantiate the full production consensus driver from this configuration, and validator-set changes after genesis are not implemented. The local development block-production endpoint remains a development coordinator, not distributed BFT consensus.

## Tests

- Validator order is canonical.
- Membership and voting-power changes alter the fingerprint.
- Duplicate keys, malformed public keys, zero power, and power overflow are rejected.
- Config loading rejects modified validator membership or power.

Run:

```sh
go test ./core -run Genesis -count=1 -v
go test ./nodeapp ./...
go test -race ./...
go vet ./...
```

The genesis fingerprint format is now version 2. Earlier fingerprints and node configuration files require deliberate migration.
