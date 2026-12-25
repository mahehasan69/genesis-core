# State Transition & Execution Hardening v1.9

Genesis 1.9 tightens canonical state transition rules and adds backend-conformance tests.

## Canonical block invariants

Every ledger backend reaches the same `Ledger.ApplyBlock` validation path. A block must:
- have a valid hash and the exact next height;
- link to the current canonical parent;
- have a non-negative timestamp no earlier than the parent timestamp;
- not overflow the chain height;
- contain valid signed transactions with unique IDs;
- advance each sender nonce by exactly one, without nonce overflow;
- preserve sender solvency and recipient balance bounds.

A block is evaluated against a cloned account view. Account balances, receipts, and block history are published only after every transaction passes. A rejected block must leave all three unchanged.

## Deterministic execution checks

The test suite now compares the in-memory, JSON-persistent, and bbolt ledgers using the same signed transaction sequence. It checks canonical height, state root, block hash, receipt commitment, and receipt lookup after persistence recovery. Boundary tests cover negative/regressing timestamps, maximum height and nonce, recipient-balance overflow, and atomic rejection.

## Important boundaries

- Timestamp validity is now a canonical ledger rule, not merely a block-producer convenience. Consensus still needs to define an agreed timestamp policy and tolerate clock differences appropriately.
- This milestone does not introduce fees charged to balances, gas markets, rewards, smart contracts, fork choice, reorganization, or validator-set transitions.
- Fuzz seed tests exercise malformed transaction shapes; they are not a substitute for long-running fuzz campaigns, formal verification, or an independent security audit.
- The chain remains experimental and must not hold real value.
