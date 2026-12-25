# Genesis 4.0 — Operator Query CLI

Genesis 4.0 adds CLI commands for common read-only node queries, backed by the bounded local HTTP API.

## Commands

```sh
genesis status
genesis peers
genesis fees
genesis supply
genesis account --address <public-key-hex>
genesis block --height 12
genesis blocks --from 10 --to 20
genesis transaction --id <transaction-id>
genesis receipt --id <transaction-id>
genesis block-summary --height 12
```

Every command supports `--api` to select the local node API base URL. Address and hash arguments are validated as 32-byte lowercase hexadecimal values. Heights are parsed as unsigned integers. Block ranges are checked against the same bounded query limit enforced by the server.

## Tests

- CLI account command calls the expected API route and query parameter.
- Malformed account addresses and transaction IDs are rejected before network access.
- Excessive block ranges are rejected locally.
- API responses are printed as formatted JSON.

Run:

```sh
go test ./cmd/genesis -run 'OperatorQuery|Transfer|Wallet' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Security boundary

The operator API remains loopback-only. Do not expose it to the public internet; remote authentication and authorization are still outstanding.
