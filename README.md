# Genesis Core

Genesis Core is an experimental, original Layer-1 blockchain implementation built from the ground up.

> **Status: experimental prototype.** This repository is not production-ready, does not provide a public network, and must not be used to hold real value.

## Current scope

- Ed25519 transaction signatures and SHA-256 transaction/block identifiers
- Basic account balances, nonces, sequential block linking, and validation
- Append-only local block archive with reload and chain-integrity checks
- Experimental validator sets with deterministic weighted proposer selection
- Ed25519-signed prevote/precommit messages and duplicate-safe >2/3 quorum accounting

The consensus package contains primitives only. It does not implement the complete BFT state machine, locking, round changes, networking, validator-set transitions, or production finality. Persistent account-state recovery, validator economics, wallet software, RPC APIs, and an explorer are also not implemented.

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

See [Protocol v0.1](docs/PROTOCOL-v0.1.md) and [Consensus Foundations v0.3](docs/CONSENSUS-v0.3.md).
