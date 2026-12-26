# Timeout State Atomicity — v5.2

## Changes

Timeout aggregation now builds and verifies a private candidate message set before publishing it. An incomplete but authenticated timeout set is retained only when certificate construction reports insufficient quorum. Invalid lock combinations, malformed candidates, and round-overflow rejection do not mutate the timeout journal.

Applying a verified timeout certificate now merges into a private copy of the local timeout set. If a certificate contains a conflicting lock decision from a validator already recorded locally, application returns an equivocation error without partially merging messages, publishing a certificate, or advancing the round.

The maximum round is rejected before any timeout state is changed. The successful path publishes the merged timeout set, certificate, and one-step round advancement together.

## Regression coverage

Tests cover invalid conflicting-lock candidate rollback, conflicting local timeout rollback, and maximum-round overflow without mutation. These tests run in the normal, race-detected, and static-analysis CI workflow.

## Scope

This hardens timeout state mutation and error atomicity. It does not establish a complete BFT proof, automatic deadline scheduling, full fork-choice behavior, production network security, or public-launch readiness. Genesis remains experimental.
