# Offline Light-Client Verification — Genesis 4.8

Genesis 4.8 adds `genesis verify-finality`, an offline verifier for a JSON range of finalized headers and their signed commit certificates.

## Input files

Validator set file (`--validators`) is a JSON array with lowercase 32-byte Ed25519 public keys and positive voting power:

```json
[
  {"public_key":"<64 lowercase hex characters>","power":1}
]
```

Finalized header file (`--headers`) is a JSON array of `lightclient.FinalizedHeader` values. Each entry contains a compact block header and a `consensus.CommitCertificate` with its signed precommit votes.

## Verify

```sh
genesis verify-finality \
  --headers finalized-headers.json \
  --validators validators.json \
  --chain-id my-chain \
  --trusted-height 0 \
  --trusted-hash <trusted-genesis-block-hash> \\
  --validator-fingerprint <trusted-validator-set-fingerprint>
```

The CLI rejects unknown JSON fields and trailing data, limits the validator file to 1 MiB and the header file to 64 MiB, limits validator sets to 4096 entries and header ranges to 10000 entries, checks every certificate and header link, and prints a verification result plus a deterministic digest.

## Trust boundary

The optional `--validator-fingerprint` pins the supplied validator file to an independently trusted set fingerprint. The verifier does not discover or authenticate the trusted anchor or fingerprint for the operator. The trusted hash and validator set must be obtained through a secure, independent process. This version applies one fixed validator set to the whole range; it does not verify validator-set transitions. Do not treat it as production-grade mainnet light-client security until validator-set transition proofs, trust-period/weak-subjectivity policy, and external protocol review are complete.
