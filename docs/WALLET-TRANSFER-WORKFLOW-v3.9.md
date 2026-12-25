# Genesis 3.9 — Safer Wallet Transfer Workflow

Genesis 3.9 improves the encrypted-wallet transfer command so users do not have to guess the chain ID or account nonce.

## Transfer workflow

1. Decrypt the local wallet in process memory.
2. Query `/status` to read the active chain ID unless `--chain-id` was explicitly supplied.
3. Query `/account` using the wallet's public address.
4. Choose the next account nonce automatically unless `--nonce` was explicitly supplied; a supplied nonce must match the node's expected next nonce.
5. Sign the chain-bound transaction with the selected chain ID, amount, nonce and fee cap/tip.
6. Request `/fee-quote` and validate the returned estimate.
7. Check amount plus estimated fee for arithmetic overflow and sufficient account balance.
8. Submit the signed transaction to `/tx`.

The decrypted private key is cleared from the transfer function's byte slice after signing. The node independently verifies signatures, chain binding, fee policy, nonce and balance during admission and block execution.

## CLI

```sh
export GENESIS_WALLET_PASSWORD='use-a-long-unique-secret'
genesis transfer --key-file ./wallets/alice.json --to <recipient-public-key-hex> --amount 100 --fee-cap 1000 --tip 2
```

Optional `--chain-id` and `--nonce` overrides are supported, but an explicit nonce must equal the next nonce reported by the node. The fee cap must cover the active base fee.

## Tests

A local HTTP test node verifies that the CLI reads chain ID and nonce, signs the expected transaction, requests a fee quote, and submits it. A stale explicit nonce is rejected before submission. Balance and uint64 overflow checks are also enforced.

Run:

```sh
go test ./cmd/genesis -run 'Transfer|Wallet' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Security boundary

The CLI trusts the configured node API for the reported chain ID, account state and fee quote. A compromised node can misreport these values; the signed transaction still binds to the chosen chain ID and the network validates it independently. For high-value use, a trusted RPC source, hardware wallet and independent transaction verification will be required.
