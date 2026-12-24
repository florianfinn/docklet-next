# M65 connections and backups acceptance — 2026-12-24

The accepted package is main `d0e0f6cf207814530572b0d1bbdc5a3ad052dc7f`. It is the squash of the
[M65 closing PR #913](https://github.com/florianfinn/docklet-next/pull/913) from head `a19f8732`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M65 (closing #886) covers #486 and four items of #880. No migration; agent contract 35 and Edge
protocol 1 are unchanged. Design:
[streamed snapshot downloads](../design/edge-threat-review.md#streamed-snapshot-downloads),
[volume backups](../design/volume-backups.md) and [host onboarding](../design/host-onboarding.md).

- **Streamed Edge snapshot downloads (S1, #486).** The hub answers at once and streams while the
  snapshot restores, without the 512 MiB cap and within 30 minutes. The agent advertises the
  capability and streams only when the hub asks; otherwise both keep the buffered path. A window of 16
  numbered frames holds the producer while the browser is slow. A failure, a missing frame or a closed
  tunnel aborts the browser body. Edge uses the browser download, so a refusal is a failed download.
- **Remove the Tailscale credential (S2).** A confirmed action deletes the saved credential and turns
  the route off. The hub's tailnet identity stays.
- **Small items (S3).** A typed hub address survives route changes; the offline notice adds when the
  peer was last seen; file and upload restores have their own titles; the proxy guide explains late
  live updates behind chained proxies.

Roles:
- The Claude main thread planned the milestone, wrote the design and S1, integrated every step and
  corrected the proxy guide.
- A Claude worker implemented S2 and S3. A first worker start failed before any work because the
  provider did not accept the requested model.
- Codex ran the design review, both step reviews and the closing review. Claude ran the candidate and
  exact-main runs.

| Review | Outcome |
| --- | --- |
| Design review | Failed with two blockers on the streamed download: the agent's five-minute limits and the relation of the window to the delivery timeout. Both were resolved in the design before the start. |
| S1 `923feb31` (red) | Passed without findings. |
| S2 (red) and S3, `2b92f01a` to `372ea1fb` | Passed without findings. |
| Closing review on `a19f8732` | Passed without findings; the step-reviewed commits were unchanged. |

Decisions:
- **Maintainer, kickoff 2026-12-24:** removal deletes only the credential; late live updates are
  documented and the hub does not pad events; scope, matrix and exclusion X1; approvals up to merge
  and acceptance, without a release or deployment.
- **Main thread:** AUTO-2 to AUTO-5, posted on #886.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `41ea8904` | Accepted | A1, A3, A4, A5 and A6 on E; A7 on H and D; B1, C1 and C3 on H; C2 on H and E; REG on H, D and E. |
| Exact main | `d0e0f6cf` | Accepted | Tree equality with `a19f8732`; smoke and REG on H, D and E; X-A1 and X-A3 on E; X-B1 on H. |

Matrix cells:
- A1: 3 GiB of source data gave an archive of 1.61 GB through a proxy with a 60 second read timeout.
  The first body byte came after 62 ms, and paths, sizes and checksums equalled the source. 1.23.0
  refuses the same snapshot with 413.
- A3: stopping the producer failed the browser download and the activity; a new backup ran.
- A4: a browser cancel ended the activity after 1.1 seconds; helper and scratch volume were gone.
- A5: a limited client took 375 seconds and received the full archive. All 104 parallel API reads and
  77 of 78 page loads answered in time. The slow page waited for a new helper container, which was
  equally slow with a plain container start on the busy sandbox host.
- A6: a 1.23.0 agent behind the candidate hub kept the buffered download; the candidate agent streamed
  the same snapshot. Contents were equal.
- A7: downloads on H and D were unchanged.
- B1: removal of a synthetic credential in German and English at desktop and phone width, still
  removed after a hub restart.
- C1: a typed address survived the change between LAN and domain; an untouched one followed the route.
- C2: three different restore titles in German and English.
- C3: behind an outer proxy with TLS, HTTP/1.1 and default buffering, heartbeats came up to 60 seconds
  late. The documented settings delivered them on time.
- REG: the standard kit regression.
- X-A1: a download on E whose preparation was held for 105 seconds, behind a proxy with a 60 second
  read timeout. The first body byte came after 17 ms, the longest gap was 10.0 seconds, and the
  contents equalled the source. A silent request through the same proxy ended with 504 after 60
  seconds.
- X-A3 and X-B1 repeat A3, and B1 in English at desktop width, on the merged package.

The candidate run also found that HTTP/2 alone completed larger host updates up to 13.5 seconds late,
although the proxy guide named it as sufficient. `a19f8732` corrected the guide.

Automated bindings (CI on the merged head): the break-map tests with recorded red proofs, over
WebSocket and gRPC where the behaviour crosses the tunnel.

## Limits and follow-ups

- Exclusion X1: no real tailnet was joined. The "last seen" notice on a real peer and the hub address
  after a change from the Tailscale route have automated tests only.
- A5 passed on its second attempt; the first one had a wrong page check in the runner, with a correct
  transfer.
- Preparation took about 10 seconds in A1, so the candidate run did not exercise a preparation longer
  than the proxy timeout; X-A1 did, with a plain HTTP client. A preparation beyond its four-minute
  budget was not tried in the sandbox.
- The kit's own Security check failed on H, D and E in the candidate run because it still expected
  the older empty state; the corrected check passed. The kit was repaired before the exact-main run.
- Listed in #880: a stored credential that cannot be decrypted shows no remove action, a hidden invalid
  hub address blocks Direct onboarding, and a cancelled download is recorded as an unavailable
  repository.
