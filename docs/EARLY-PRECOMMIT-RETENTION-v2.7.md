# Genesis 2.7 — Early Precommit Retention

Genesis 2.7 fixes an ordering race in networked consensus.

## Protocol behavior

A validator may receive a valid signed precommit before it has processed enough prevotes to establish the corresponding lock. Previously, the engine discarded that precommit. The sender's message could then be deduplicated by P2P, leaving the receiver unable to assemble the precommit quorum.

The engine now:

- Verifies and records early precommits in the per-round vote index.
- Does not count them toward commit until the matching lock is established.
- Rechecks the retained matching precommits when a prevote quorum establishes the lock.
- Commits immediately if the retained precommits already form a strict quorum.
- Preserves these pending votes across durable recovery and validates that every seen vote is represented in its corresponding vote index.

The durable consensus schema is version 5. Earlier experimental state files are rejected; back up node data before upgrading.

## Tests

A regression test delivers a full precommit quorum before the prevote quorum, verifies that no premature commit occurs, then establishes the matching lock and verifies that the retained precommits complete the commit.

The full CI suite also exercises four-validator consensus over authenticated TCP with the race detector.

Run:

```sh
go test ./consensus -run 'EarlyPrecommit|Driver' -count=1 -v
go test ./p2p -run 'Validator|Timeout' -count=1 -v
go test ./...
go test -race ./...
go vet ./...
```

## Safety boundary

Precommit buffering fixes message-ordering loss; it does not complete the BFT protocol or prove safety under Byzantine behavior. Lock and valid-round rules, timeout semantics, validator-set transitions, and independent protocol review remain prerequisites for any public network. Genesis remains experimental.
