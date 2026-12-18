// Source: docklet-next/issues/880
// Revision: f3f48a1f9afb71beebd8b9efbd164dc03f4600d9
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 fixture from TestStackRootProjectHintThroughHubProxy.

export default {
  "detail": {
    "$schema": "https://example.com/schemas/base.ApiResponseDetails.json",
    "data": {
      "composeFileName": "repo/compose.yaml",
      "composeProjectHint": {
        "observed": "repo",
        "stored": "example-root"
      },
      "composeProjectName": "example-root",
      "createdAt": "",
      "dirName": "example-root",
      "id": "project",
      "isArchived": false,
      "name": "example-root",
      "path": "/srv/projects/example-root",
      "relativePath": "example-root",
      "runningCount": 0,
      "serviceCount": 1,
      "status": "stopped",
      "tags": null,
      "updatedAt": ""
    },
    "success": true
  },
  "list": {
    "$schema": "https://example.com/schemas/base.PaginatedDetails.json",
    "data": [
      {
        "composeProjectName": "example-root",
        "createdAt": "",
        "dirName": "example-root",
        "id": "project",
        "isArchived": false,
        "name": "example-root",
        "path": "/srv/projects/example-root",
        "relativePath": "example-root",
        "runningCount": 0,
        "runtimeServices": [
          {
            "image": "registry.example.com/app:1",
            "name": "app",
            "status": "not-created"
          }
        ],
        "serviceCount": 1,
        "status": "stopped",
        "tags": null,
        "updateInfo": {
          "checkedImageCount": 0,
          "errorCount": 0,
          "hasUpdate": false,
          "imageCount": 1,
          "imageRefs": [
            "registry.example.com/app:1"
          ],
          "imagesNotPulled": 0,
          "imagesWithUpdates": 0,
          "serviceUpdates": {
            "app": {
              "imageRef": "registry.example.com/app:1"
            }
          },
          "status": "unknown"
        },
        "updatedAt": ""
      }
    ],
    "pagination": {
      "currentPage": 1,
      "itemsPerPage": 20,
      "totalItems": 1,
      "totalPages": 1
    },
    "success": true
  }
};
