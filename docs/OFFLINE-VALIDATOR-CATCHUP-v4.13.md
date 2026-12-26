# Offline Validator Catch-up — v4.13

## Protocol

An authenticated peer can serve a bounded sequence of committed validator-set transition records. Each record contains the committed block header, commit certificate, and validator-set transition.

- A requester asks for records starting at its last persisted transition header height plus one.
- A serving application supplies records in ascending order through `LoadValidatorTransitions`.
- The response is directly addressed to the authenticated requester and limited to 100 records.
- The receiver verifies each certificate and transition against its currently active validator set.
- The receiver invokes `ProcessValidatorSetTransition` for each accepted record. The callback must reconcile canonical ledger state and durably persist the next set before returning success.
- The active in-memory set and transition height advance only after successful callback completion.

Use `RequestValidatorTransitionHistory(peerID)` for a selected peer or `RequestValidatorTransitionHistoryFromPeers()` to ask connected peers. The serving node must implement `LoadValidatorTransitions`; the receiving node must implement `ProcessValidatorSetTransition`.

## Tests

`TestOfflineValidatorCatchesUpMultipleCommittedSetTransitions` creates two consecutive validator-set changes, leaves one node behind, and verifies it catches up by retrieving and validating both certificate-backed records.

## Limits

The service transports and verifies records but does not itself maintain a durable transition archive. The application must retain canonical records and implement atomic persistence. This milestone does not yet include transition acknowledgements, automatic retries, peer scoring, or a quorum-based confirmation that all required validators activated. A response from one authenticated peer is not a substitute for independent state verification. Public-network launch remains blocked on these and broader consensus/security requirements.
