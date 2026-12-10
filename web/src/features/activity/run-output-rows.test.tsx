// Source: docklet-next/issues/706
// Revision: 5a6d591d1f6e0dbc2052ff01e8c938cbfa7326bc
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original raw-row presentation and Copy/Download behavioural coverage.

import { fireEvent, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { mapActivityDetail } from "@/data/http/map-dto";
import { renderRun } from "@/data/message-code";
import { downloadBlob } from "@/shared/lib/tar";
import { renderWithApp } from "@/test/render";
import failureFrames from "./testdata/runtime-failure-frames.json";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import { RunOutput } from "./RunOutput";

vi.mock("@/shared/lib/tar", () => ({ downloadBlob: vi.fn() }));
vi.mock("@/shared/hooks/use-hub-time-zone", () => ({ useHubTimeZone: () => "UTC" }));

it("keeps raw output on single scrollable rows and exports the original time, stream and indentation", async () => {
  const at = "2026-11-12T12:00:00.123Z";
  const run = renderRun(mapActivityDetail({
    activity: { id: "row-run", type: "project_deploy", environmentId: "direct", status: "success", startedAt: at, createdAt: at },
    messages: [], output: [
      { timestamp: at, stream: "stdout", text: " 0123456789ab Downloading" },
      { timestamp: at, stream: "stdout", text: " 0123456789ab Pull complete" },
      { timestamp: at, stream: "cmd", text: "  docker compose up" },
      { timestamp: at, stream: "stderr", text: " diagnostic" },
      { timestamp: at, stream: "stderr", level: "warning", text: " warning" },
    ], stepTrace: [], outputTruncated: false,
  } as never), "en-US");
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const view = renderWithApp(<RunOutput run={run} defaultOpen />);
  try {
    const rows = view.container.querySelectorAll<HTMLElement>("li[data-stream]");
    expect(rows.length).toBe(4);
    expect(rows[0]?.children.length).toBe(2);
    expect(rows[0]?.querySelector("time")?.textContent).toBe("12:00:00");
    expect(rows[0]?.querySelector("time")?.classList.contains("hidden")).toBe(true);
    expect(rows[0]?.querySelector("time")?.classList.contains("sm:block")).toBe(true);
    expect(rows[0]?.title.startsWith("12:00:00.123")).toBe(true);
    expect(rows[0]?.title.endsWith(" · 2 Fortschrittsstände in einer Zeile")).toBe(true);
    expect(rows[0]?.classList.contains("w-max")).toBe(false);
    expect(view.container.querySelector("ol")?.classList.contains("grid")).toBe(true);
    expect(view.container.querySelector("ol")?.classList.contains("grid-cols-[minmax(max-content,1fr)]")).toBe(true);
    expect(rows[0]?.lastElementChild?.classList.contains("whitespace-pre")).toBe(true);
    expect(rows[0]?.lastElementChild?.textContent).toBe("0123456789ab Pull complete");
    expect(rows[1]?.lastElementChild?.textContent).toBe("$  docker compose up");
    expect(rows[2]?.classList.contains("text-foreground/75")).toBe(true);
    expect(rows[3]?.classList.contains("border-warning")).toBe(true);
    expect(view.container.querySelector("ol")?.classList.contains("overflow-auto")).toBe(true);
    expect(view.container.querySelector('[data-slot="run-output"]')?.classList.contains("min-w-0")).toBe(true);
    // Layout guard: without containment the unwrapped lines widen the Deployments tab grid on phones.
    expect(view.container.querySelector('[data-slot="run-output"]')?.classList.contains("[contain:inline-size]")).toBe(true);
    const expected = [
      `# ${run.title}`,
      `${at} [stdout]  0123456789ab Pull complete`,
      `${at} [cmd] $   docker compose up`,
      `${at} [stderr]  diagnostic`,
      `${at} [stderr] [warn]  warning`,
    ].join("\n");
    const buttons = [...view.container.querySelectorAll("button")];
    fireEvent.click(buttons.find((b) => b.querySelector(".lucide-copy") !== null)!);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(expected));
    fireEvent.click(buttons.find((b) => b.querySelector(".lucide-download") !== null)!);
    expect(downloadBlob).toHaveBeenCalledWith("row-run.log", expected, "text/plain");
    fireEvent.click(buttons.find((b) => b.getAttribute("aria-pressed") !== null)!);
    expect(view.container.querySelectorAll("li[data-stream]").length).toBe(2);
  } finally { view.unmount(); vi.unstubAllGlobals(); }
});

it.each(["en-US", "de"] as const)("%s copies and downloads producer failure frames as plain translated lines", async (locale) => {
  setAppLocale(locale);
  const at = "2026-11-12T12:00:00Z";
  const run = renderRun(mapActivityDetail({ activity: { id: "failure-output", type: "project_update", environmentId: "direct", status: "failed", startedAt: at, createdAt: at }, messages: [], output: failureFrames.map((text) => ({ timestamp: at, stream: "stderr", text })), stepTrace: [], outputTruncated: false } as never), locale);
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const view = renderWithApp(<RunOutput run={run} defaultOpen />);
  try {
    const expected = `# ${run.title}\n${at} [stderr] ${catalogs[locale].images.errors["update_target-changed"]}\n${at} [stderr] synthetic uncoded failure`;
    const buttons = [...view.container.querySelectorAll("button")];
    fireEvent.click(buttons.find((b) => b.querySelector(".lucide-copy") !== null)!);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(expected));
    fireEvent.click(buttons.find((b) => b.querySelector(".lucide-download") !== null)!);
    expect(downloadBlob).toHaveBeenCalledWith("failure-output.log", expected, "text/plain");
    expect(view.container.textContent).not.toContain('{"error":');
  } finally { view.unmount(); vi.unstubAllGlobals(); setAppLocale("de"); }
});
