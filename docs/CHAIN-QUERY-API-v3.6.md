# Genesis 3.6 — Read-Only Chain Query API

Genesis 3.6 expands the local operator HTTP API with bounded read-only chain queries.

## Endpoints

All endpoints are served by the loopback-only operator API. They are not exposed to remote interfaces because remote API authentication and authorization are not yet implemented.

| Endpoint | Method | Purpose |
|---|---|---|
| `/account?address=<hex>` | GET | Account balance and nonce |
| `/account-proof?address=<hex>` | GET | Merkle membership proof against the current account-state root |
| `/block?height=<n>` | GET | One canonical block |
| `/block-header?height=<n>` | GET | Compact block header including transaction root |
| `/block-headers?from=<n>&to=<n>` | GET | Bounded compact header range for trusted-anchor verification |
| `/blocks?from=<n>&to=<n>` | GET | Inclusive block range, bounded by `MaxLedgerQueryRange` |
| `/transaction?id=<hex>` | GET | Canonical transaction and block/index location |
| `/transaction-proof?id=<hex>` | GET | Transaction inclusion proof and committing block header |
| `/receipt?id=<hex>` | GET | Execution and fee settlement receipt |
| `/block-summary?height=<n>` | GET | Per-block transfer, resource and fee summary |
| `/supply` | GET | Initial, circulating, burned and minted supply invariant |
| `/fees` | GET | Active deterministic fee policy |
| `/fee-quote` | POST | Validate a signed chain-bound transaction and return its deterministic fee quote |

The runtime mempool validates the chain ID and fee policy at admission and recovery. `/fee-quote` accepts a signed transaction JSON body (maximum 1 MiB), validates its chain binding, and returns the estimated fee or a clear validation error. Address and transaction identifiers are validated as lowercase hexadecimal. Heights must parse as unsigned integers. Block ranges are bounded by the ledger query limit; unknown blocks, transactions and receipts return not-found responses.

## Tests

The API integration test creates a real bbolt chain, signs a chain-bound transaction, produces and applies a fee-settled block, and exercises account, block, range, transaction, receipt and summary queries. It also checks malformed input and missing block behavior.

Run:

```sh
go test ./nodeapp -run 'ReadOnlyChainQuery|OperatorAPI' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Security boundary

The HTTP API intentionally binds only to loopback. Do not expose it through a reverse proxy or public interface until authentication, authorization, request quotas, API versioning and operational security controls are implemented.


Genesis 8.6 adds read-only governance queries: `GET /governance/proposals?limit=50&offset=0` lists block-committed proposals in pages (limit 1–100; list entries omit payload bytes), and `GET /governance/proposal?id=<proposal-id>` returns the proposal, its weighted votes, current canonical height, and governance root. The `/economics/status` response now reports `canonical_governance: true` and the canonical governance root; any legacy application-side governance store is reported separately.


## Slashing evidence records (Genesis 8.7)

- `GET /slashing/records?limit=50&offset=0` returns canonical penalty records sorted by evidence ID. Limit is 1–100 and offset is bounded.
- `GET /slashing/record?id=<64-character-lowercase-hex-evidence-id>` returns one record or 404.
- `GET /economics/status` includes `slashing_records`.
