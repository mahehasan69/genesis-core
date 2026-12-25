# Genesis 2.6 — Timeout Equivocation Evidence Propagation

Genesis 2.6 makes timeout equivocation evidence usable outside the local durable engine.

## Evidence format and validation

A `TimeoutEquivocationEvidence` contains two independently signed timeout messages. Verification requires both signatures to be valid for the same chain, height, round, and validator, while reporting different lock states.

The durable consensus state schema is version 4. Earlier version-3 engine files are rejected rather than silently interpreted without the new evidence field; preserve a backup before upgrading any existing experimental node data. The durable driver exposes defensive copies of retained evidence. The P2P service accepts reports from any authenticated peer, verifies both signatures against the configured validator set, deduplicates the evidence, and relays it to connected peers. Applications may receive evidence through `ProcessTimeoutEvidence` for archival, operator review, or future governance/slashing logic.

The reporter does not need to be the accused validator; the proof is carried by the two signed messages.

## Tests

- Invalid signatures and mismatched contexts are rejected by the evidence verifier.
- Durable timeout equivocation records survive restart.
- Valid evidence is relayed between independent authenticated TCP peers.

Run:

```sh
go test ./consensus -run Timeout -count=1 -v
go test ./p2p -run Timeout -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Limitations

This does not implement slashing, stake accounting, validator removal, governance, or a complete evidence-retention policy. Evidence propagation is experimental and applications remain responsible for durable archival and policy decisions. Genesis is not production-ready.
