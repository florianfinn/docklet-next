// Source: docklet-next/issues/858
// Revision: 43d73315a471f4b84b8495dc3264e2192eea3bf5
// Retrieved: 2026-12-14
// License: Apache-2.0
// Deviations: Original M61 storage card regression coverage.

import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import type { Volume } from "@/domain/volumes";
import { renderWithApp } from "@/test/render";
import { StorageCard } from "./StorageCard";

afterEach(() => {
  cleanup();
  setAppLocale("de");
});

it("summarizes missing backups and unknown sizes but keeps unavailable and failed backups on their tiles", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const hostId = (await adapter.listHosts())[0]!.id;
  const stackId = "test-stack";
  const volume = (name: string, extra?: Partial<Volume>): Volume => ({
    id: name, name, hostId, kind: "volume", source: "/data", sizeBytes: 1234, createdAt: "2026-12-14T00:00:00Z",
    labels: {}, consumers: [{ stackId, service: "app", containerId: "test-app", containerName: "app", target: "/data", readOnly: false, running: true }],
    ...extra,
  });
  const volumes = [
    volume("app-state", { sizeUnavailable: true }),
    volume("worker-cache"),
    volume("read-only", { backupUnavailable: true, sizeUnavailable: true }),
    volume("failed-state", { lastBackup: {
      id: "backup-test", volumeId: "failed-state", targetId: "target-test", startedAt: "2026-12-14T00:00:00Z",
      status: "failed", trigger: "manual", stoppedContainers: false,
    } }),
    volume("unrelated", { consumers: [], sizeUnavailable: true }),
  ];
  adapter.listVolumes = async () => volumes;
  renderWithApp(<StorageCard stackId={stackId} hostId={hostId} />, adapter);
  await screen.findByText("No backup (2)");
  expect(screen.getAllByText("Unknown size (2)").length).toBe(1);
  const tile = (name: string) => within(screen.getByRole("link", { name }).closest("li")!);
  expect(tile("app-state").queryByText("No backup") === null).toBe(true);
  expect(tile("app-state").queryByText(/1\.2/) === null).toBe(true);
  expect(tile("read-only").getByText(/unavailable/i) !== null).toBe(true);
  expect(tile("failed-state").getByText(/failed/i, { selector: "span" }) !== null).toBe(true);
  expect(screen.queryByRole("link", { name: "unrelated" }) === null).toBe(true);
  await userEvent.click(screen.getByRole("button", { name: /No backup \(2\)/ }));
  expect((await screen.findByRole("tooltip")).textContent).toBe("app-state, worker-cache");
  await userEvent.keyboard("{Escape}");
  await userEvent.click(screen.getByRole("button", { name: /Unknown size \(2\)/ }));
  expect((await screen.findByRole("tooltip")).textContent).toBe("app-state, read-only");
});
