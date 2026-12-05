// Source: docklet-next/backend/pkg/projects/health_wait_skip_web_test.go
// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Generated frozen lists from the real wait state machine.

export const healthSkipLists = {
  "awaitingVerification": [
    "app"
  ],
  "notRunningOrCompleted": [
    "migration"
  ],
  "starting": [
    "warming"
  ]
};
