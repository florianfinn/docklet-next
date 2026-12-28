<!--
Source: docklet-next/issues/274
Revision: 32e24a1b5260c98b6ce490ce2c1f6f50413c1e83
Retrieved: 2026-11-07
License: Apache-2.0
Deviations: Original reverse-proxy requirements for the hub; release-container listener and explicit forwarding configuration (#363).
-->

# Running the hub behind a reverse proxy

The release Compose package publishes `127.0.0.1:3552` on the Docker host; inside the container,
the image listens on `0.0.0.0:3552`. A bare hub process can use `LISTEN=127.0.0.1`, `PORT=3552`.
Place an operator reverse proxy in front for TLS and the public name. These examples assume the
proxy runs on the Docker host and use `docklet.example.com`; replace it with your own name.
A containerised proxy needs a configured network path to the hub rather than its own loopback.
See [installation](../install.md) for package and sign-in settings.

## Requirements

- **Dedicated name at the domain root.** Serve the hub at `https://docklet.example.com/`. Sub-path
  hosting (`https://example.com/docklet/`) is unsupported for assets, routing, API, WebSockets, sign-in
  and links. Set `APP_URL=https://docklet.example.com` exactly. Browser requests that change state must
  carry this exact `Origin`; the hub refuses others with 403.
- **WebSocket upgrades** on `/api/environments/*/ws/...` (container logs, stats and terminal, project
  logs, system stats). Forward `Upgrade` and `Connection` headers.
- **Unbuffered server-sent events** on `GET /api/stream`. Live updates (activity progress, finished
  actions, host state) arrive over this stream. The hub sends `Content-Type: text/event-stream`,
  `Cache-Control: no-store, no-cache, must-revalidate` and `X-Accel-Buffering: no`, and a heartbeat every
  15 seconds. A proxy that buffers the response delivers events in clusters: pages then show running
  actions or old counts for seconds to minutes after the hub finished them. Keep the read timeout on this
  route at 60 seconds or more so the heartbeat holds the connection open.
- **HTTP/2 between browser and proxy is recommended.** Over HTTP/1.1 a browser opens at most six
  connections per name. Over HTTP/1.1 the web interface shares five of them fairly between hosts and keeps
  one for live updates; an agent that stops answering is limited to one connection once the hub reports it
  unavailable (after at most 20 seconds), so the other hosts keep loading. When several agents stop answering at once, their slow reads can
  still hold connections, and pages for healthy hosts wait until the hub's 20 second inventory bound or the
  browser's 30 second per-host budget ends those reads. With HTTP/2 the reads share one connection and
  other pages keep loading.
- **Forwarded headers.** Send `X-Forwarded-For` and `X-Forwarded-Proto`. List the proxy's CIDR in
  `TRUSTED_PROXIES` so the hub records the client address. Only listed ranges are trusted, including
  when the loopback default applies. Private and link-local proxies must be listed explicitly;
  without ranges the direct peer address is used. All visitors then share the proxy's address and
  with it one sign-in rate limit, and the hub does not recognise HTTPS, so session cookies lack the
  `Secure` attribute. This setting does not grant sign-in trust
  (see the [sign-in mode](../install.md#sign-in-mode) for proxy sign-in).
- **Long downloads.** A volume or bind snapshot download starts at once and sends a few bytes every
  10 seconds while the snapshot is prepared, so a read timeout of 60 seconds or more is enough. An Edge
  agent from 1.23.0 or earlier still prepares the download completely before the first byte (up to three
  minutes, at most 512 MiB), and a proxy with a shorter first-byte or read timeout ends it with 504.
  Update the agent, or raise the read timeout for the hub (for example to 10 minutes).
- **Encoded path characters.** The hub refuses addresses under `/api/environments/` that contain encoded
  `/ ? # % \`, encoded letters, digits or `- . _ ~`, or encoded whitespace and control characters, with
  400 `request.path-encoded`. Do not let the proxy re-encode or decode request paths.

## Pass the proxy settings into the container

The Compose files of the package and of the README pass `APP_URL`, the sign-in inputs
and `TRUSTED_PROXIES` from `.env` into the hub. Files from version 1.24.1 or earlier do
not forward `TRUSTED_PROXIES`; add this entry to `services.hub.environment`:

```yaml
services:
  hub:
    environment:
      TRUSTED_PROXIES: ${TRUSTED_PROXIES:-}
```

Set it to the actual proxy peer networks seen inside the hub container, as
comma-separated CIDRs (`/32` for one IPv4 address, `/128` for one IPv6 address).
Container networking can change the peer address. A documentation-only example is
`TRUSTED_PROXIES=192.0.2.10/32,2001:db8::/32`. Do not copy example networks as an
operational trust policy. Auto-trust for a bare process bound to loopback does
not apply to the image's `0.0.0.0` listener. Recreate the hub using the same
project and env file after configuration changes.

For Edge agents, also forward WebSocket upgrades on `/api/tunnel/connect`. A
gRPC transport on that path needs HTTP/2 with trailers through to the hub; the
HTTP/1.1 upstream examples below support the WebSocket transport. Keep
`/api/environments/pair` and `/api/tunnel/*` reachable with their agent-token
transport authentication, without forcing browser sign-in. The examples below
forward every path at the domain root. If the proxy enforces its own login,
configure these transport paths or select a reachable internal hub address for
agents. `AUTH_TRUSTED_PROXIES` remains the separate browser identity policy.

## Nginx or OpenResty

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name docklet.example.com;

    location / {
        proxy_pass http://127.0.0.1:3552;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_read_timeout 600s;
    }

    location = /api/stream {
        proxy_pass http://127.0.0.1:3552;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 120s;
    }
}

# In the http block:
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}
```

## Caddy

Caddy forwards WebSocket upgrades and flushes `text/event-stream` responses without further
configuration.

```caddy
docklet.example.com {
    reverse_proxy 127.0.0.1:3552
}
```

## Traefik

Do not attach a buffering middleware to the hub's router; Traefik streams responses by default.
Traefik forwards WebSocket upgrades without extra settings.

```yaml
http:
  routers:
    docklet:
      rule: Host(`docklet.example.com`)
      entryPoints: [websecure]
      service: docklet
      tls: {}
  services:
    docklet:
      loadBalancer:
        servers:
          - url: http://127.0.0.1:3552
```

For long snapshot downloads, keep the entry point's `respondingTimeouts.writeTimeout` unset (its
default) or above the whole transfer. For Edge agents from 1.23.0 or earlier, also keep the servers
transport's `responseHeaderTimeout` unset or above the preparation time.

## Chained proxies

When a request passes two nginx proxies, for example a public one in front of one next to the hub,
only the proxy next to the hub sees `X-Accel-Buffering: no`. Nginx acts on this header and does not
pass it on, so the outer proxy may buffer `/api/stream` again. Live updates then arrive in clusters
although the inner proxy is configured correctly.

Two chained nginx 1.28.3 proxies with TLS on the outer one, in front of a hub (2026-12-24), gave these
delays:

| Outer proxy | Heartbeats | Larger host updates |
| --- | --- | --- |
| HTTP/1.1 and default buffering | up to 60 seconds | up to 60 seconds |
| HTTP/2 and default buffering | none | up to 13.5 seconds |
| `proxy_buffering off` | none | none |
| Default buffering, with the header passed on by the inner proxy | none | none |

HTTP/2 is still recommended for the connection limit described under [Requirements](#requirements), but
it does not replace one of these two settings:

- **No buffering for the stream on the outer proxy:**

  ```nginx
  location = /api/stream {
      proxy_pass https://inner.example.com;
      proxy_http_version 1.1;
      proxy_set_header Host $host;
      proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
      proxy_set_header X-Forwarded-Proto $scheme;
      proxy_set_header Connection "";
      proxy_buffering off;
      proxy_read_timeout 120s;
  }
  ```

- **The header passed on by the inner proxy.** Add this line to its `location = /api/stream`:

  ```nginx
  proxy_pass_header X-Accel-Buffering;
  ```

The hub cannot detect a buffering outer proxy. Check the chain from a browser that uses the public name.

## Checking the setup

- Open the dashboard, start an action and watch it finish: the activity should leave the running state
  within about two seconds of finishing, without a page reload.
- Open a container's logs or terminal: the stream should connect and stay open.
- In the browser developer tools, the protocol column for hub requests should show `h2`.
