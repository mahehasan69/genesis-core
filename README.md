# Genesis Core

Genesis Core is an experimental, original Layer-1 blockchain implementation built from the ground up.

> **Status: experimental prototype.** This repository is not production-ready, does not provide a public network, and must not be used to hold real value.

## Current scope

- Ed25519 transaction signatures and SHA-256 transaction/block identifiers
- Basic account balances, nonces, sequential block linking, and validation
- Append-only local block archive with reload and chain-integrity checks
- Deterministic validator sets and weighted proposer selection
- Signed proposals and prevote/precommit messages
- Experimental in-memory consensus rounds, lock tracking, quorum checks, and equivocation evidence

The consensus engine is a simplified research prototype. It is not a complete proven BFT protocol: it lacks nil votes, valid-round certificates, a durable consensus WAL, networking, validator-set transitions, and formal safety/liveness guarantees. It must not secure real assets.

## Requirements

- Go 1.23 or later

## Run tests

```sh
go test ./...
```

## Run the local demo

```sh
go run ./cmd/genesis
```

## Project principles

1. Build an independent protocol; do not fork another chain framework.
2. Use established cryptographic primitives. Do not invent cryptography.
3. Make protocol rules explicit, deterministic, and testable.
4. Treat security review and independent audits as prerequisites for any public launch.
5. Never describe experimental software as secure or production-ready without evidence.

See [Protocol v0.1](docs/PROTOCOL-v0.1.md), [Consensus Foundations v0.3](docs/CONSENSUS-v0.3.md), and [Consensus Engine v0.4](docs/CONSENSUS-v0.4.md).
