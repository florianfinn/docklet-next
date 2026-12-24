// Source: docklet-next/issues/290
// Revision: b9b59ae92f1b09eb828940860971002eab9267b6
// Retrieved: 2026-11-01
// License: Apache-2.0
// Deviations: Original Direct streaming download transport regressions.

import { afterEach, describe, expect, it, vi } from "vitest";
import { backupFixture } from "./backups.test-support";

afterEach(() => vi.restoreAllMocks());

describe("volume backup download transport (#290)", () => {
  it.each(["first", "second"])("hands the download of host %s to the browser without reading the archive (#486)", async (host) => {
    const f = backupFixture();
    const clicks: { href: string; download: string }[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    await expect(f.api.downloadBackup(`${host}~data`, "snapshot")).resolves.toBeUndefined();
    expect(clicks).toEqual([{ href: `/api/environments/${host}/volumes/backups/snapshot/download`, download: "data-snapshot.tar.gz" }]);
    expect(f.state.requests.some((r) => r.path.endsWith("/download"))).toBe(false);
    expect(document.querySelector("a[download]") === null).toBe(true);
  });
});
