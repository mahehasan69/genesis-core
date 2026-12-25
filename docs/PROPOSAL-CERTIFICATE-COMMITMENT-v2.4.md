# Genesis 2.4 — Proposal Certificate Commitment

Genesis 2.4 closes a proposal-signature malleability gap: the proposer signature
now commits to the exact valid-round prevote certificate, not merely the
certificate's round number.

## Proposal encoding v0.5

The proposal signing domain is now
`GENESIS-CONSENSUS-PROPOSAL-v0.5`. Signing bytes include the valid-round vote
count and, for every vote in canonical validator-public-key order, the complete
vote signing payload and its Ed25519 signature.

`SignProposal` deep-copies and sorts the certificate before signing.
`Proposal.Verify` rejects non-canonical ordering, duplicate signer keys,
wrong chain/height/round/step/block context, invalid signatures, and insufficient
voting power. Replacing a valid certificate with a different valid quorum
certificate after proposal signing invalidates the proposal signature.

The durable consensus state schema is version 2. Old schema-1 state is rejected
rather than silently interpreted under the new proposal-signature rules.

## P2P compatibility

The P2P handshake and message-signing domain are bumped to protocol v0.6.
Nodes using older wire/signature rules cannot join this protocol version.

## Tests

- Exact valid-round certificate is bound to the proposal signature.
- An alternate but independently valid quorum certificate is rejected after
  replacement.
- Non-canonical certificate ordering and tampered signatures are rejected.
- Existing proposal, durable recovery, four-validator TCP and timeout tests
  continue to run in the full CI suite.

Run:

```sh
go test ./consensus -run Proposal -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Remaining consensus limitations

This does not complete BFT safety. Timeout messages still do not carry the
validator's lock/valid-value proof, and timeout certificates do not yet prove
which locked value a new proposer must preserve. Nil prevotes, complete
valid-round/lock transfer, validator-set changes, complete consensus WAL,
automatic height progression, formal safety/liveness proofs, and independent
protocol review remain outstanding. Do not use Genesis to secure real assets.
