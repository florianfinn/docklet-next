// Source: docklet-next/backend/internal/activity/runtime_health_skip_test.go
// Revision: 140446a921e9ecce377a247e5f0d1ad00135a788
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Generated SDK producer metadata and warning; dynamic identity and time omitted.

export const healthSkipFixture = {
  "settled": {
    "deployServices": {
      "plan": true,
      "prepared": true,
      "services": [
        {
          "health": "skipped",
          "image": "never",
          "name": "app",
          "start": "done"
        }
      ],
      "v": 1
    }
  },
  "waiting": {
    "deployServices": {
      "plan": true,
      "prepared": true,
      "services": [
        {
          "health": "running",
          "image": "never",
          "name": "app",
          "start": "done"
        }
      ],
      "v": 1
    },
    "healthWait": {
      "skippable": true
    }
  },
  "warning": {
    "code": "deploy.health-wait-skipped",
    "level": "warning",
    "payload": {
      "awaitingVerification": [
        "app"
      ],
      "notRunningOrCompleted": [],
      "starting": []
    }
  }
};
