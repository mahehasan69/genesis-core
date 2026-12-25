# Genesis 2.5 — Durable Timeout Journal Consistency

Genesis 2.5 strengthens crash recovery for timeout-driven round changes.

## Recovery invariants

On startup, the durable engine now verifies that:

- Every timeout certificate is valid for the configured chain, height, validator set, and round.
- Every signed timeout included in a completed certificate is also present in that round's persisted timeout-message journal, with identical signing bytes and signature.
- Every completed round below the recovered current round has its corresponding timeout certificate.
- Partial timeout messages may remain for the current round, but cannot substitute for a missing completed-round certificate.
- Stale-round timeout retries are signature-verified before an already-known certificate is returned; malformed or foreign messages cannot masquerade as a completed transition.

A correctly checksummed state file that violates these relationships is rejected with `ErrDurableState`. The engine does not silently repair or reinterpret it.

Timeout equivocations are also retained as signed evidence. The first timeout remains in the per-round journal, the conflicting second timeout is stored as evidence (not admitted to a certificate), and both are validated again during recovery. Durable storage errors still fail closed.

## Regression coverage

- Recovery rejects a certificate whose signer message is absent from the persisted timeout journal.
- Recovery rejects a missing certificate for a completed round.
- Conflicting signed timeout decisions are preserved across restart.
- Malformed stale-round timeout retries are rejected even when a certificate for that round is already known.
- Existing timeout quorum, restart, signer-guard, networked timeout, race, and static-analysis tests remain part of CI.

Run:

```sh
go test ./consensus -run 'Timeout|DurableRecovery' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Scope

This validates consistency between persisted timeout messages, certificates, and round advancement. It does not prove the complete consensus protocol safe under Byzantine schedules, replace an append-only consensus WAL, or provide formal safety/liveness guarantees. Genesis remains experimental and must not secure real assets.
