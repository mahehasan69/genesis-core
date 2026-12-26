# Genesis 8.7 — Canonical double-sign slashing

Genesis 8.7 adds a signed, chain-bound transaction for submitting double-sign evidence and applies the resulting penalty inside canonical block execution.

## Evidence format

A report contains two signed consensus votes. Each vote must:
- use the same chain ID, height, round, consensus step and validator public key;
- have a different canonical 32-byte lowercase block hash;
- carry a valid Ed25519 signature over the existing `GENESIS-CONSENSUS-VOTE-v0.3` signing domain.

Evidence for the current or a future height is rejected. The evidence also carries the complete canonical validator-set snapshot and its fingerprint for the offence height. Canonical block execution compares that fingerprint with the validator set committed by genesis or the preceding canonical block; a reporter cannot invent a validator set or power distribution. The offender must be a member of that historically committed set. The report transaction itself is signed by the reporter, binds the chain ID, offender public key and full evidence payload, and pays the normal transaction fee.

Go API:

```go
var report core.Transaction
err := report.SignDoubleSignReportForChain(
    reporterPrivateKey,
    chainID,
    economics.DoubleSignEvidence{\n        First: firstVote,\n        Second: secondVote,\n        ValidatorSet: historicalSetEntries,\n        ValidatorSetFingerprint: historicalSetFingerprint,\n    },
    feeCapPerUnit,
    tipPerUnit,
)
```

`historicalSetEntries` must contain every validator public key and its exact voting power from the offence height. Its fingerprint must match the canonical chain commitment. Set the reporter transaction's account nonce before signing. Submit the signed transaction through the ordinary node transaction endpoint. A validator application can obtain evidence in the exact JSON schema accepted by the CLI with `driver.DoubleSignReportEvidence()` and `json.Marshal`; this includes the offence-height validator-set snapshot and fingerprint. The operator CLI can then submit it with an encrypted reporter wallet: `genesis report-double-sign --evidence-file evidence.json --key-file wallet.key --api http://127.0.0.1:8545`. It reads the chain ID and next nonce from the node, obtains a fee quote, verifies the reporter balance, signs the evidence transaction, and submits it. Set `GENESIS_WALLET_PASSWORD` (or `--password-env`) for the wallet password.

## Deterministic penalty

The network genesis policy controls:
- `SlashDoubleSignPPM`: fraction of the offender's bonded and unbonding stake removed;
- `SlashBurnPPM`: fraction of the slashed amount permanently burned.

The protocol aggregates stake per delegator for the offending validator, calculates each delegator's proportional penalty with integer floor division, removes the penalty from bonded stake first and then from unbonding entries in their canonical order, and assigns the resulting amount to burned supply and the community pool. Liquid balances are not directly slashed.

Every accepted evidence ID is recorded in economic state. Re-submitting the same signed offence cannot penalize stake twice. The slash record, evidence ID, offender, offence context, amounts and application height are included in the economic state root. Canonical block replay therefore reproduces the same penalty. The economic state commitment domain is now v3, the block hash domain is v9, the genesis fingerprint commits the new economic-root version, JSON ledger schema is v14, and bbolt schema is v17 (including persisted genesis-validator metadata); older database schemas are rejected rather than silently reinterpreted.

## Query API

- `GET /economics/status` includes `slashing_records`.
- `GET /slashing/records?limit=50&offset=0` returns bounded, ID-sorted records (limit 1–100).
- `GET /slashing/record?id=<64-character-evidence-id>` returns one record.

## Tests

The suite covers valid signatures, tampering, wrong-chain and same-height evidence, duplicate-report protection across store restart, deterministic bonded/unbonding penalties, burn/community accounting, canonical block production and application, and the total-supply invariant.

## Important limitations

This is a first canonical double-sign penalty path, not a complete slashing policy or audited validator-security system. Evidence is submitted by transactions; automatic evidence extraction and relay from consensus nodes is not yet implemented. Downtime penalties, jail/un-jail lifecycle, appeal windows, reporter incentives, validator-set activation from post-slash stake, and formal Byzantine safety analysis remain future work. The development default policy sets slashing rates to zero; each network must explicitly configure and audit its own policy. Do not use this for real funds.
