# Genesis Core

Genesis Core is an experimental, original Layer-1 blockchain implementation built from the ground up.

> **Status: experimental prototype.** This repository is not production-ready, does not provide a public network, and must not be used to hold real value.

## Current scope

- Ed25519 transaction signatures
- SHA-256 transaction and block identifiers
- Basic account balances and nonces
- Sequential block linking and validation
- In-memory ledger and deterministic genesis block
- Append-only local block archive with reload and chain-integrity checks

Consensus, peer-to-peer networking, persistent account-state recovery, validator economics, wallet software, RPC APIs, and an explorer are not implemented yet. The local block archive is experimental and is not production database storage.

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

See [Protocol v0.1](docs/PROTOCOL-v0.1.md) for the initial draft.
