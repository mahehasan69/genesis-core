# Genesis 4.4 — Trusted-Anchor Header Chain Verification

Genesis 4.4 adds structural verification of a bounded sequence of compact block headers starting from an independently trusted height and hash.

## Verification rules

- Trusted anchor hash must be a canonical 32-byte lowercase hex hash.
- Header sequence must begin at trusted height + 1.
- Each header hash and transaction root must verify.
- Each header's parent hash must equal the preceding trusted or verified block hash.
- Heights must increase exactly by one without uint64 overflow.
- Timestamps must not regress within the supplied sequence.
- Each non-genesis header must use the protocol's committed base fee.
- The requested range is bounded by the ledger query limit.

The API exposes `GET /block-headers?from=<n>&to=<n>`. The CLI verifies a range:

```sh
genesis verify-headers --from 1 --to 100 --trusted-height 0 --trusted-hash <trusted-genesis-block-hash>
```

## Important security limitation

This verifies header integrity and parent continuity only. It does not verify validator signatures, quorum certificates, validator-set transitions, fork choice or consensus finality. The trusted anchor must come from an independently verified source. A malicious node can still present a self-consistent but non-finalized chain.

## Tests

- Valid header ranges verify from a trusted genesis anchor.
- Broken parent links, timestamp regressions, invalid hashes, wrong fee parameters and malformed anchors are rejected.
- API and CLI range bounds are enforced.

Run:

```sh
go test ./core -run 'VerifyHeaderChain' -count=1 -v
go test ./nodeapp ./cmd/genesis -run 'Header' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```
