# Genesis 2.2 — Networked Validator Driver

Genesis 2.2 adds an optional integration path between the experimental
validator driver and authenticated P2P consensus messages.

## Network adapter

The P2P service can now be configured with:

- `ProcessProposal`: validate and persist a received proposal through the
  local driver, then return the local guarded prevote.
- `ProcessVote`: persist a received vote through the local driver, then return
  a guarded precommit or a quorum commit action.
- `OnConsensusCommit`: notify the application when its local driver records
  a precommit quorum.

The service relays returned votes over the existing signed, chain-bound TCP
transport. The peer transport identity must match the proposer or validator
identity already checked by the P2P service.

The older error-only `HandleProposal` and `HandleVote` callbacks remain
available for applications that do not use the driver.

## Acceptance test

`TestFourValidatorDriversReachCommitOverAuthenticatedTCP` starts four
independent Ed25519 identities, durable driver journals, and TCP nodes. It
fully connects the peers, submits a proposal from the deterministic proposer,
and checks that each driver's durable state records the same commit.

Run it with:

```sh
go test ./p2p -run TestFourValidatorDriversReachCommitOverAuthenticatedTCP -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Safety boundary

This is the first real transport wiring for the experimental driver, not a
production BFT protocol. The callback reports a local consensus decision; it
does not itself apply a block to the canonical ledger or advance to the next
height. Applications must independently validate and apply the committed block
and reconcile the driver before continuing.

The protocol still lacks complete timeout certificates and nil-vote handling,
fully specified valid-round transitions, dynamic validator-set changes,
automatic height progression, a production-grade consensus WAL, fork choice
and reorganization rules, and formal safety/liveness proofs. The test uses
loopback TCP and does not establish hostile-network security or Byzantine
fault tolerance. Do not use this implementation for public funds or mainnet.
