# Genesis 15 — Certified Block Batch Transport

This batch adds an opt-in certificate-carrying synchronization path to P2P.

## Implemented

- A synchronized item carries both its block and commit certificate.
- A serving peer obtains certificates through the local `LoadCommitCertificate` callback; it never invents or accepts a peer-supplied validator set.
- A receiving peer resolves the historical validator set locally for each block height and verifies the certificate, chain ID, height, hash, block hash, and contiguous parent linkage.
- The receiver validates the entire batch before invoking `ApplyCertifiedBatch` exactly once. The application callback is responsible for atomically persisting certificates and applying the batch.
- `RequireCertifiedSync` rejects legacy block-only batches. The legacy path remains available only when an operator has not enabled the certified mode.

## Integration contract

To enable certified synchronization, configure:
- `RequireCertifiedSync: true`
- `LoadCommitCertificate` on serving peers
- `ValidatorSetForHeight` on receiving peers
- `ApplyCertifiedBatch` on receiving peers, implemented as an atomic application transaction

The callback is intentionally not replaced with a loop of single-block writes: partial batch application would make interrupted synchronization ambiguous.

## Remaining Genesis 15 work

This transport is not yet wired into every node runtime. The next work must provide an atomic ledger operation that stores each certificate and applies the corresponding block batch in one durable transaction, connect runtime historical validator-set lookup on non-validator nodes, and test restart/resume and partition/rejoin across independent runtimes. No production-ready synchronization claim is made by this transport layer alone.
