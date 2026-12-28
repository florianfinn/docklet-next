# Identity and sign-in policy

Decision #68 implements the sign-in boundary of #58; M29 (#518) revises how the mode
is selected ([first-run setup](first-run-setup.md)). The hub has one effective mode:
`local`, `proxy` or `none`. First-run setup stores it and **Settings** › **Sign-in**
changes it at runtime (`PUT /api/auth/sign-in`). A non-empty `AUTH_MODE` forces the
mode, and for `proxy` the header and trusted networks, from the environment; the
stored value is then ignored and the UI shows it locked. Unknown forced values
prevent hub startup. Agent and Edge listeners keep their own transport
authentication and do not use the hub sign-in policy.

`local` authenticates the existing local administrator using a password, database
sessions, access tokens and browser cookies. The proxy identity header has no
meaning in this mode. The mutable legacy `authLocalEnabled` setting cannot select
another mode; API updates to it are rejected. Additional users and their resource
rights are decided in [simple users](simple-users.md) (M15).
Clients read the active policy from `GET /api/auth/mode`, not the legacy
`authLocalEnabled` setting, whose stored value does not describe none/proxy mode.

The web Sign-in section shows and changes this policy. In `local` mode,
`/login` uses the cookie session and CSRF contract; in `proxy` mode, a rejected
request explains that sign-in happens through the proxy; `none` skips the login
screen. There is no built-in administrator: setup creates the first one in every
mode. The administrator's profile language is stored in
the core and applied when the UI loads.

`none` maps every ordinary hub request to the global administrator. `proxy` maps
each accepted proxy identity to that same persisted administrator ID unless
`AUTH_PROXY_ADMIN_USERS` is set and not blank; then the listed identities map to the
administrator, other identities map to the account with exactly that username (with that
account's rights, administrator included) or are refused, and `AUTH_PROXY_LOGOUT_URL` names the proxy's sign-out address
([simple users](simple-users.md) §6 and §8). For identities mapped to the
administrator, proxy names are request-scoped activity attribution, not local accounts, role assignments or
password identities. The account is resolved by effective global administrative
permissions, so renaming its username does not change the mapping.

## Proxy trust boundary

The identity header defaults to `Remote-User`. The trusted proxy list is a required,
comma-separated list of literal IPv4/IPv6 addresses or CIDRs in proxy mode (stored,
or `AUTH_TRUSTED_PROXIES` when forced). There is no identity-trust default,
including when the listener binds to loopback. Invalid list members, all-address
`/0` networks and invalid HTTP header names are refused when stored and prevent
startup when forced.

The hub parses the direct socket peer from `Request.RemoteAddr`. Framework client
IP extraction, `Forwarded` and `X-Forwarded-For` never establish identity. A peer
outside the list, a malformed peer address, a missing/empty identity or duplicate
identity headers returns 401. `TRUSTED_PROXIES` remains a separate forwarding
metadata setting and cannot authorize sign-in.
Identity values must be valid UTF-8 containing only printable characters;
controls are rejected before surrounding spaces are trimmed. IPv4-mapped socket
peers are matched against their unmapped IPv4 address.

The trusted proxy is responsible for authenticating its client, removing any
client-provided identity header and setting exactly one authoritative value. Each
additional hop must preserve that boundary at the trusted final proxy. Adding a
shared proxy network to the list authorizes every peer in that network to assert
administrator identity. The hub cannot distinguish compromised trusted peers
from legitimate proxy authentication. TLS termination and the connection to the
hub remain operator responsibilities.

## Exclusive access and session lifetime

Huma REST routes, Echo WebSocket/diagnostics streams and environment forwarding
share the startup policy. Proxy mode does not accept local password login,
refresh, local Bearer tokens, browser sessions or personal API keys as a second
sign-in path. In none mode local login/refresh/password endpoints are also
unavailable. Environment bootstrap keys, agent access tokens and Edge tunnel
credentials retain their existing machine contracts.
They do not become proxy user identities. Public API operations retain their
existing contracts, including health probes and the pairing handler that validates
its own environment bootstrap key; mode selection does not add a user sign-in
requirement to those operations.

Before serving requests, startup compares its effective mode with internal `authLastMode`.
Every stored policy change revokes all sessions in the same transaction, then
publishes the new policy; a request reads one policy snapshot.
A different or unrecorded mode atomically revokes existing sessions and records
the mode in the existing settings table. A failed write rolls the transaction back
and prevents readiness. Access/browser verification checks the mode before any
cache hit. Startup clears the verification cache; returning to local mode cannot
resurrect an older session. A same-mode restart preserves valid local sessions.
Restored database sessions are independently revoked by the backup subsystem.
Mode changes revoke sessions only. Users, personal/scoped API keys, environment
bootstrap/access tokens created or retained during none/proxy
mode persist when local mode resumes. Operators must review users and credentials
and revoke or rotate unwanted access; switching modes does not remove it.

## Browser request protection

Every ordinary state-changing hub request in every mode requires an exact allowed
Origin and a double-submit CSRF token. Allowed origins follow `APP_URL` and the
existing development-origin policy. Header presence alone never bypasses either
check; cookie-less proxy identity receives the same protection. In local mode,
validated Bearer tokens and personal/scoped API keys authenticate explicit
cookie-less non-browser requests without Origin or CSRF tokens. Invalid or expired explicit
credentials return 401, allowing the CLI to refresh and retry. Requests with
cookies stay strict even when they carry header credentials. An operation can
ignore a header and authenticate the cookie instead. Proxy and none modes never
grant this local exception.
Startup normalizes the APP_URL scheme and host to lowercase and removes default
HTTP/HTTPS ports; nondefault ports remain part of the exact origin.

Local `POST /api/auth/login` and `POST /api/auth/refresh` also allow a missing
Origin only when no Cookie header is present. These endpoints authenticate the
explicit password/refresh token in the body and carry no ambient authority. A
browser Origin or any cookie requires the ordinary Origin and CSRF pair. The
shipped CLI uses these cookie-less flows; credentials still validate downstream.

A safe API GET/HEAD issues a random 32-byte token through `X-CSRF-Token` and a
host-only, HttpOnly, SameSite=Strict cookie. Trusted HTTPS context uses a Secure
`__Host-` cookie. Responses carrying bootstrap tokens use `Cache-Control: no-store`.
A writer sends the header back with the cookie. Missing/wrong Origin or a missing,
wrong or malformed cookie/header token pair returns 403. The public
`GET /api/auth/mode` is the documented bootstrap endpoint; its mode is read-only
and constrained to the three protocol values in OpenAPI and generated types.
The web HTTP adapter serializes the first tokenless API request so concurrent
reads share its cookie/header pair. It supplies the token for fetch writes and
XHR uploads; a CSRF-specific fetch 403 refreshes the token through one safe GET
and retries the write once. Credential-check 401s stay inline rather than
broadcasting session loss.

Only independently authenticated machine ingress keeps its separate contract:
agent-only listeners, validated environment-token requests and Edge tunnel tokens. Unvalidated Bearer/API-key or proxy headers do
not qualify. Local, direct environment and Edge-proxied WebSockets require the
same exact allowed Origin, including terminal upgrades. Request Host and other
localhost ports never expand that list. An absent Origin requires a validated
explicit credential and no Cookie header; none/proxy browser streams cannot use
an absent Origin.
Environment forwarding checks original client authority before injecting agent
tokens. This policy does not protect against same-origin script compromise or a
compromised authenticated proxy. It does not add per-user isolation.

## Host names in none mode

In `none` mode a request without a credential acts as the administrator. A foreign web
page can point its own name at the hub (DNS rebinding) and read every answer, because the
browser then treats the hub as part of that page. The hub therefore accepts such requests
only under its own names: the host of `APP_URL`, IP addresses, single-label names and names
below `.localhost`, `.local`, `.lan`, `.home.arpa` and `.internal`. Others answer 403
`access.host-not-allowed`, and switching to none mode under such a name is refused. A proxy
in front of the hub must pass the original `Host`. The check is part of the mode decision, so agents, pairing and
health checks are unaffected. In `local` mode the cookie is bound to the host; in `proxy`
mode the browser is not a trusted peer.

## Password writes and sign-in

- Only password operations write the password hash and the forced change. Profile writes and
  the sign-in time never carry them, so a value read before a reset cannot return.
- Changing the own password replaces only the hash that was verified. If a reset came first,
  the change is refused.
- A session is created in one transaction with a check that the account is enabled and still
  has the verified hash.
- The sign-in settings take a password only on the way into local sign-in, not while it is active.
- An administrator sets a password through `reset-password`, which applies the password rules,
  forces a change and ends the sessions. `PUT /users/{id}` takes no password.
- An exact username wins over the same text used as another account's email. A new email that
  another account uses as email or username is refused; older duplicates stay.
- Every refused sign-in runs one password hash. Changing a password is limited to five
  attempts per minute and user.

## Operator recovery

`AUTH_RESET_ADMIN_PASSWORD` supplies a replacement password at startup. It must
satisfy the configured local password policy. After the normal database lock and
administrator initialization, startup atomically updates that administrator's
password and revokes its sessions. It clears cached token verifications, consumes
the in-memory value once per start and logs the reset without the value. Failure
prevents startup. Operators remove the environment value after use; leaving it in
the environment applies it again after the next restart.

Without a forced `AUTH_MODE`, the reset also stores local sign-in and revokes all
sessions, so it recovers from a lost password, a locking proxy setting and an
unreadable stored policy alike. A forced mode stays in effect; only the password
changes. While first-run setup is pending the reset is ignored. There is no
password-reset CLI.
All four startup variables support the existing `_FILE` and
`__FILE` loader variants; deployment and secret-file details belong to the
[hub package](../../deploy/hub/README.md). The active mode and token bootstrap are
read-only contracts used by the production login, setup and profile screens.

Switching to local mode in Settings requires a password for the caller's own
account; an administrator created in `none` or `proxy` mode sets it in that step.
