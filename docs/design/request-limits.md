# Request limits

What a caller can make the hub or an agent hold in memory or on disk. A caller that has
not authenticated gets at most 64 KiB on the tunnel routes and 1 MiB on other public
operations. An authenticated caller gets a limit that belongs to the operation.

File references are relative to `backend/`.

| Entry | Limit | Where |
| --- | --- | --- |
| `POST /api/tunnel/poll` | token and certificate first, then 4 KiB | `pkg/libarcane/edge/poll_control.go` |
| First WebSocket tunnel message | 64 KiB within 10 seconds; the normal frame limit applies after it | `pkg/libarcane/edge/tunnel.go` |
| gRPC tunnel | the interceptor authenticates before the first message; a sender the hub does not read is held back | `pkg/libarcane/edge/server.go` |
| Stored Edge event | 256 KiB, 120 per minute, burst 300 per host | `pkg/libarcane/edge/event_limit.go` |
| Edge notification dispatch | 1 MiB, 300 per minute, own budget | `pkg/libarcane/edge/event_limit.go` |
| Typed JSON body | 1 MiB (Huma default) or `MaxBodyBytes` | the operation |
| Raw body | `MaxBodyBytes`, required | the operation |
| Multipart form | avatar: configured size; workspaces: 20 times the configured file size, at most 1 GiB; plus 1 MiB each | `pkg/utils/handlerutil/multipart_limit.go` |
| Volume files forwarded to another host | 1 GiB plus 1 MiB; the host applies its own limit | `internal/middleware/environment.go` |
| Request forwarded to an Edge host | 512 MiB, held in hub memory | `pkg/libarcane/edge/proxy.go` |

## Rules

- **Raw and multipart bodies state a limit.** Huma has a default only for typed bodies.
  `TestEveryRequestBodyHasALimit` in `api` fails for an operation without one.
- **Multipart files leave with the request.** `net/http` removes the temporary files only
  through the request it created. The middleware chain replaces that request, so
  `BoundMultipart` removes them after the handler. The deprecated archive upload in
  `internal/upload` does the same itself and keeps its own size rules. The hub buffers
  forwarded volume files on disk until it has read the permissions they need; that buffer
  has no name, so nothing stays after a refusal, a disconnect or a crash.
- **Events never displace a notification.** Both use the same tunnel message, and an Edge
  agent gets no answer to a dispatch. They therefore have separate budgets, which belong to
  the host and outlive its sessions. Dropped messages are logged with type, title and
  reason, at a limited rate. The steady budget still allows about 30 MiB per minute from a
  hostile agent until the retention job runs.
- **Agent requests stay at the stored address.** Hub clients for agents refuse redirects
  (`httpx.WithoutRedirects`): forwarded requests, hub requests, restarts, health probes
  and both WebSocket bridges. A redirect would send the request body and the agent token
  to an address the agent chose. An agent behind a proxy that redirects HTTP to HTTPS
  needs its final address; the connection test answers `host.address-redirects`.
