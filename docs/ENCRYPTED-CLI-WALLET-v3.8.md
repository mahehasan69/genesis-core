# Genesis 3.8 — Encrypted CLI Wallets

Genesis 3.8 replaces plaintext CLI private-key files with password-encrypted wallet files.

## Wallet format

- Ed25519 private key encrypted with AES-256-GCM.
- PBKDF2-HMAC-SHA256 key derivation with 600,000 iterations and a random 16-byte salt.
- Random 12-byte GCM nonce.
- Wallet version, KDF, iteration count, public address, salt, nonce and ciphertext are stored in strict JSON.
- The wallet public address is authenticated as AEAD associated data and checked against the decrypted private key.
- Wallet files are created exclusively with mode 0600; their contents are synced; containing-directory sync is best-effort where the operating system permits. Existing files are never overwritten.

## CLI usage

Set a password in the environment (at least 12 characters), then create a wallet:

```sh
export GENESIS_WALLET_PASSWORD='use-a-long-unique-secret'
genesis wallet --key-file ./wallets/alice.json
```

Send a transaction using the encrypted file. The CLI reads the chain ID and next nonce from the node, obtains a fee quote, and checks the account balance before submission:

```sh
export GENESIS_WALLET_PASSWORD='use-a-long-unique-secret'
genesis transfer --key-file ./wallets/alice.json --to <recipient-public-key-hex> --amount 100 --fee-cap 1000 --tip 2
```

Use a different password environment variable name with `--password-env`. Avoid putting passwords directly in command-line arguments, shell history or source control.

## Tests

- PBKDF2 known-answer test.
- Encryption/decryption round trip.
- Wrong password and modified ciphertext rejection.
- Unsupported wallet format rejection.
- Password length enforcement.
- File mode 0600 and overwrite refusal.

Run:

```sh
go test ./cmd/genesis -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Recovery warning

There is no seed phrase or password recovery service. Losing the password makes the encrypted wallet unusable. Back up both the encrypted wallet file and password separately. This is a basic local software wallet, not a hardware wallet; it has not received an external cryptographic audit. Never use it to secure real funds at this stage.
