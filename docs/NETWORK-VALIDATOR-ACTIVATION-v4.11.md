# Network-Wide Validator Activation — Genesis 4.11

Genesis 4.11 adds authenticated peer propagation for validator-set transitions.

## Message

`validator_set_transition` carries the committed block header, its commit certificate, and the complete `ValidatorSetTransition` payload. Each receiving node independently verifies:

- the header hash and its next-validator-set fingerprint commitment;
- the certificate's chain ID, height, block hash, validator-set fingerprint and strict weighted quorum under the currently active set;
- the transition's previous-set fingerprint, complete validator list, next-set fingerprint and exact activation height.

Only after cryptographic verification does the node invoke `ProcessValidatorSetTransition`. The application callback is responsible for confirming that the transition header is canonical, reconciling the local ledger and durable consensus driver, and persisting its own activation state. If the callback fails, the service does not activate the new set.

On success, the service atomically replaces its active validator set for subsequent proposal, vote, timeout and evidence verification, then relays the transition to peers. A per-service transition lock prevents concurrent activation races; old or duplicate transition heights are rejected.

## API

Applications configure `ServiceConfig.ProcessValidatorSetTransition` and call `Service.BroadcastValidatorSetTransition` with the committed header, certificate and transition payload. The callback receives the fully verified next validator set.

## Important limitations

This is the network transport and service activation layer, not a complete network-wide atomic commit protocol. The callback must implement canonical-chain checks and durable local driver handoff. Nodes must not assume that a successful local broadcast means every peer has activated; operators need activation acknowledgements, retry/reconciliation, and explicit behavior for nodes that miss the transition. Validator key rotation also requires a coordinated transport identity/reconnection plan. The current loopback integration test demonstrates propagation among four authenticated nodes, not public-network resilience or Byzantine fault tolerance.

## Test

`TestValidatorSetTransitionActivatesAcrossAuthenticatedNetwork` creates four independently authenticated TCP nodes, verifies a transition certificate under the old set, broadcasts the transition and checks every service activates the same new validator-set fingerprint.
