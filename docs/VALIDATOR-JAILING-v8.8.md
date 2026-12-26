# Genesis 8.8 — Validator jailing and unjailing

Genesis 8.8 adds a deterministic jail lifecycle after canonical double-sign slashing.

## Genesis policy

Configure the minimum jail period in blocks when initializing the network:

```sh
genesis init --double-sign-jail-blocks 100
```

A value of zero disables jailing. The value is committed into the genesis economics fingerprint; validators must use the same policy.

## Jail transition

When canonical execution accepts double-sign evidence:
- the configured stake penalty is applied;
- a jail record is committed for the offender;
- the jail deadline is calculated as the evidence-processing block height plus `DoubleSignJailBlocks`;
- a later offence extends an existing active jail to the later deadline;
- the jail record and deadline are included in the economic state root.

Jailed validators are excluded from the stake-derived validator and reward candidate list. Their delegated stake remains recorded and is not confiscated by the jail mechanism itself.

## Unjailing

The validator must wait until a block height strictly greater than the committed jail deadline, restore at least the genesis minimum self-bond, and submit a signed self-authorized action:

```sh
genesis unjail --key-file wallet.key
```

The wallet public key identifies the validator; no amount or third-party validator argument is accepted. The node checks the validator account's next nonce and fee quote before submission. A delegated account cannot unjail someone else's validator.

The canonical state records the unjail height. An early request, insufficient self-bond, or non-owner request rejects the entire block transition.

## Query API

- `GET /economics/status` includes `jailed_validators`, the count of validators whose jail record has not been cleared.
- `GET /jail/records?limit=50&offset=0` returns bounded jail history.
- `GET /jail/record?validator=<lowercase-public-key-hex>` returns one validator's latest jail record.

## State and storage versioning

The economic state commitment domain is v4, the block hash domain is v10, and the genesis economics fingerprint domain is v4. JSON ledger schema is v15 and bbolt schema is v18. Older storage schemas are rejected rather than silently reinterpreted.

## Tests

Coverage includes jail creation and deadline overflow, exclusion from validator/reward eligibility, early-un-jail rejection, non-owner rejection, minimum self-bond restoration, CLI signing, API validation, canonical block execution, and bbolt recovery.

## Limitations

Jailing affects stake-derived validator/reward candidate selection, but automatic network-wide active validator-set replacement is still a separate transition that must be proposed, committed, and activated through the validator-set transition protocol. Downtime-based jailing, appeal windows, and external security review are not implemented. The development default keeps jail duration disabled; configure and audit network policy before any real-value deployment.
