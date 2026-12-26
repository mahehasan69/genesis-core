# Validator Activation Recovery — v4.12

## Purpose

A P2P service must not restart with the validator set that was configured at process launch if the canonical chain has already activated a later set. The application owns durable consensus state; the transport service now exposes an explicit restore boundary.

## Application contract

- `LoadValidatorSetState` returns the currently active validator set and the height of the last successfully activated transition.
- `NewService` invokes this callback before attaching the service as the node's message handler.
- A load error or nil validator set fails service construction closed.
- `ProcessValidatorSetTransition` must verify the transition against canonical ledger state, reconcile the local durable validator driver, and persist the new active set plus activation height before returning nil.
- The service changes its in-memory active validator set only after that callback succeeds.
- `ActiveValidatorSet` and `LastValidatorTransitionHeight` expose the restored/active state for diagnostics.

All proposal, vote, timeout, timeout-evidence, and local broadcast validation now consult the active validator set rather than the original startup configuration. This is necessary after activation because retaining the original set would reject valid messages signed by the newly active validators.

## Recovery test

`TestServiceRestoresPersistedValidatorActivationOnRestart` constructs a service with an original configuration set and an application loader returning a later set and activation height. It asserts that the service starts with the persisted set and height.

## Security and remaining work

The service does not own a database and cannot guarantee durability if the application callback lies, fails to fsync, or stores inconsistent data. Applications must atomically persist the active set, transition certificate, transition record, and activation height with their canonical ledger state.

This milestone does not yet implement peer acknowledgements, durable replicated transition-history exchange, automatic catch-up for validators that were offline across multiple changes, or key-rotation coordination. Those remain required before dynamic validator membership can be considered production-ready. Loopback integration tests are not proof of Byzantine safety or hostile-network security.
