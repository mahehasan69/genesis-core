# Genesis 2.1 — Validator Driver

Genesis 2.1 adds an application-controlled bridge between the existing durable
round engine, the persistent signer guard, and the deterministic validator set.

## Driver responsibilities

- Refuses to start unless the local Ed25519 key belongs to the configured set.
- Lets only the deterministic proposer create a proposal for the current height/round.
- Validates and durably stores proposals before returning a local prevote.
- Persists the signer decision before returning a signature.
- Persists received votes through the durable engine.
- Produces a guarded precommit only after the engine reports a prevote quorum.
- Exposes a commit action only after a precommit quorum.
- Requires the application to reconcile a durable commit with its canonical ledger.

## Integration boundary

The driver deliberately does not own TCP networking, timers, validator-set
governance, or canonical block application. The application must relay returned
proposal/vote messages, schedule round timeouts, validate the proposed block
against its own deterministic execution rules, and apply a committed block
before moving to the next height.

This is an integration layer over the repository's simplified experimental
consensus state machine. It is not a complete or formally verified BFT protocol.
It does not prove safety/liveness under Byzantine faults, implement nil votes or
timeout certificates, select a fork, or coordinate validator-set changes.
Do not use it for public funds or production mainnet.

## Tests

```sh
go test ./consensus -run 'TestFourValidatorDriverReachesDurableQuorumCommit|TestDriverRejectsNonValidatorKey' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```
