// Source: docklet-next/issues/808
// Revision: e153cf3ba6f6c43314e46b4db7f2e134821e6d03
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original findings workload join and navigation regressions.

import { within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { Finding, ScannedImage } from "@/domain/model";
import { renderWithApp } from "@/test/render";
import { FindingsTab } from "./SecurityTabs";

const fit = vi.hoisted(() => ({ view: "table" }));
vi.mock("@/shared/hooks/use-fit-view", () => ({ useFitView: () => ({ view: fit.view, ref: { current: null } }) }));
const findings: Finding[] = ["direct", "edge", "missing"].map((hostId) => ({ hostId, id: "CVE-2099-0001", imageId: "sha256:shared", image: "example/app:1", pkg: "pkg", installed: "1", severity: "high", cvss: 8, title: "Example" }));
const images: ScannedImage[] = ["direct", "edge"].map((hostId) => ({ hostId, id: `${hostId}~sha256:shared`, ref: "example/app:1", counts: { critical: 0, high: 1, medium: 0, low: 0, unknown: 0 }, usage: "running", scannedAt: "2026-12-08T12:00:00Z", workloads: [{ kind: "stack", hostId, id: `${hostId}~app`, name: `${hostId} stack`, running: true }] }));

it.each(["table", "condensed", "cards"])("joins host and image, leaves orphan findings unlinked and navigates without opening the sheet in %s", async (view) => {
  fit.view = view;
  const open = vi.fn();
  const result = renderWithApp(<FindingsTab findings={findings} images={images} hosts={new Map()} highlight={null} onOpen={open} />);
  const rows = [...result.container.querySelectorAll<HTMLElement>("[data-security-row]")];
  expect(rows).toHaveLength(3);
  expect(rows.map((r) => [...r.querySelectorAll("[data-workload]")].map((a) => a.getAttribute("href")))).toEqual([["/stacks/direct~app"], ["/stacks/edge~app"], []]);
  const image = within(rows[0]!).getByRole("link", { name: "example/app:1" });
  const target = new URL(image.getAttribute("href")!, "https://hub.example.com");
  expect([target.pathname, target.searchParams.get("tab"), target.searchParams.get("scope")]).toEqual(["/security", "findings", "image:direct~sha256:shared"]);
  await userEvent.click(image);
  expect(open).not.toHaveBeenCalled();
  result.unmount();
  const second = renderWithApp(<FindingsTab findings={findings} images={images} hosts={new Map()} highlight={null} onOpen={open} />);
  await userEvent.click(second.container.querySelector<HTMLElement>("[data-workload]")!);
  expect(open).not.toHaveBeenCalled();
  second.unmount();
  const third = renderWithApp(<FindingsTab findings={findings} images={[]} hosts={new Map()} highlight={null} onOpen={open} />);
  expect(third.container.querySelectorAll("[data-workload]")).toHaveLength(0);
  await userEvent.click(third.container.querySelector<HTMLElement>("[data-security-row]")!);
  expect(open).toHaveBeenCalledTimes(1);
});
