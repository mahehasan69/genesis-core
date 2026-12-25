# Validator-Signed Finality Certificates — Genesis 4.7

Genesis 4.7 adds a canonical commit-certificate primitive over existing signed consensus precommits.

## Certificate rules

- Every included vote must be a valid Ed25519 `PRECOMMIT` for exactly one chain ID, height, round, and block hash.
- Signers must belong to the supplied validator set and appear in strictly increasing public-key order, with no duplicates.
- The certificate commits to the canonical validator-set fingerprint.
- Voting power must be strictly greater than two-thirds; exactly two-thirds is rejected.
- `BuildCommitCertificate` defensively copies and sorts votes. `Verify` checks all signatures, context, membership, ordering, and weighted quorum. `Digest` gives the canonical certificate a deterministic identifier.

Example:

```go
cert, err := consensus.BuildCommitCertificate(votes, validatorSet, chainID, height, round, blockHash)
if err != nil { return err }
if err := cert.Verify(validatorSet); err != nil { return err }
digest, err := cert.Digest()
```

## Security boundary

A certificate proves that the supplied validator set signed a strict weighted precommit quorum for the named block hash. It does not independently prove that the validator set itself is the correct set for that height, nor does it prove a header's transaction execution. The validator-set fingerprint prevents accidental cross-set interpretation but is not a trust anchor. A light client still needs a trusted genesis/validator set and authenticated validator-set transitions. Genesis currently has no production-ready dynamic validator-set transition mechanism; certificates must not be treated as mainnet finality until that protocol is specified and audited.

## Tests

- 3-of-4 equal-power quorum and weighted 7-of-10 quorum.
- Exactly two-thirds rejected.
- Wrong chain/height/round/block, validator set, signature, step, duplicate signer, and noncanonical order rejected.
- Deterministic digest independent of input vote order.
- Defensive copies and JSON round-trip verification.
