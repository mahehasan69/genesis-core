# Genesis 2.3 — Signed Timeout Certificates

Genesis 2.3 adds signed per-validator timeout messages and a deterministic
certificate rule for moving the experimental consensus engine to the next round.

## Protocol rule

A timeout message binds:

- chain ID
- block height
- round
- validator public key

The Ed25519 signature uses the domain `GENESIS-CONSENSUS-TIMEOUT-v1`.
Timeout certificates contain a canonical public-key-sorted list of unique
validator messages and require strictly more than two-thirds of configured
voting power. Exactly two-thirds is insufficient.

A validator's timeout decision is appended and fsynced to the existing signer
journal before the signature is returned. The durable consensus state stores
partial timeout messages, completed certificates, and the round advancement.
A verified quorum certificate advances exactly one round and clears the
previous proposal while preserving the existing lock.

## Network behavior

The P2P service supports the `consensus_timeout` message. It verifies the
message signature, chain and height, checks that the authenticated peer identity
matches the validator key, passes it to the application callback, then relays
it through signed peer transport. Applications use `Driver.Timeout()` to
create and locally record a timeout and `Driver.HandleTimeout()` to process
peer messages.

## Tests

The suite covers strict quorum arithmetic, duplicate and tampered messages,
durable round advancement and restart recovery, signer-journal retry behavior,
and four independent TCP validators advancing after a networked timeout quorum.

```sh
go test ./consensus -run Timeout -count=1 -v
go test ./p2p -run Timeout -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Limitations

This milestone does not provide a complete Tendermint-style timeout protocol.
Timeout messages do not carry valid-round proofs, nil prevotes, locked-value
proofs, or a timeout certificate for a higher valid round. The current engine
still does not fully specify lock/unlock safety across every adversarial
schedule, does not advance block heights automatically, and has no formal
safety/liveness proof. Timeout timing is still controlled by the embedding
application; no production timer policy is supplied. TCP tests on loopback do
not establish hostile-network security. Genesis remains experimental and must
not secure real assets.
