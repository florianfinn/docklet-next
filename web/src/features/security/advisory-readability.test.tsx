// Source: docklet-next/issues/737
// Revision: c8ea171bd44540b317a7f47f21256dcb2f88ac33
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original readability regressions for the advisory detail. M51 #737: readability redesign.

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { setAppLocale } from "@/app/i18n/locale-store";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { advisoryKey, type AdvisoryRead } from "@/data/vulnerability-advisory";
import { decodeAdvisory } from "@/data/http/vulnerability-advisory";
import { decodeCandidates } from "@/data/http/vulnerability-candidates";
import fixture from "@/data/http/testdata/vulnerability-advisory.json";
import candidates from "@/data/http/testdata/vulnerability-candidates.json";
import { renderWithApp } from "@/test/render";
import { AdvisoryContent } from "./AdvisoryContent";
import { cvssShown, groupReferences, highestSeverity, imageLabel, paragraphs, shortImageId, summarize } from "./advisory-format";

afterEach(() => { setAppLocale("de"); localStorage.clear(); });

function rich(): AdvisoryRead {
  const detail = decodeAdvisory(fixture, "CVE-2099-0001"), a = detail.advisory!;
  Object.assign(a, { kev: true, epss: 0.4213, severity: "HIGH", cvss: { v2Score: 0, v3Score: 9.1, v3Vector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:N" }, description: "First paragraph.\n\n\n\nSecond paragraph.", references: ["https://a.example.com/one", "https://a.example.com/two?x=1", "https://www.b.example.org/three", "javascript:example()"] });
  detail.occurrences[1]!.severity = "CRITICAL";
  detail.occurrences[1]!.imageRefs = ["example.com/app:1@sha256:" + "a".repeat(64)];
  return { key: advisoryKey("CVE-2099-0001"), hosts: [{ hostId: "example", detail }] };
}
function show(data = rich()) {
  const adapter = createDemoAdapter();
  adapter.getCapability = async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true });
  return { adapter, ...renderWithApp(<AdvisoryContent data={data} hosts={new Map()} onRetry={() => {}} />, adapter) };
}

describe("advisory format helpers", () => {
  it("collapses blank-line runs into paragraphs and keeps single breaks", () => {
    expect(paragraphs("a\nb\n\n \n\nc\r\n\r\nd")).toEqual(["a\nb", "c", "d"]);
  });
  it("hides CVSS versions without a positive score or vector", () => {
    expect([cvssShown(0), cvssShown(undefined), cvssShown(0, "AV:N"), cvssShown(5)]).toEqual([false, false, true, true]);
  });
  it("groups HTTP references by host and keeps other values plain", () => {
    expect(groupReferences(["https://www.example.com/a?b=1", "http://example.com/c", "https://example.org", "mailto:x@example.com"])).toEqual({
      groups: [{ host: "example.com", links: [{ href: "https://www.example.com/a?b=1", label: "/a?b=1" }, { href: "http://example.com/c", label: "/c" }] }, { host: "example.org", links: [{ href: "https://example.org/", label: "/" }] }],
      plain: ["mailto:x@example.com"],
    });
  });
  it("drops digests from image labels and shortens bare image IDs", () => {
    expect(imageLabel({ imageRefs: ["r/app:1@sha256:" + "b".repeat(64), "r/app:1"], imageId: "x" })).toBe("r/app:1");
    expect(imageLabel({ imageRefs: [], imageId: "sha256:" + "c".repeat(64) })).toBe("c".repeat(12));
    expect(shortImageId("not-a-digest")).toBe("not-a-digest");
  });
  it("takes the highest occurrence severity and counts unknown usage as a lower bound", () => {
    const data = rich();
    expect(highestSeverity(data.hosts[0]!.detail!.occurrences, "LOW")).toBe("critical");
    expect(summarize(data)).toEqual({ images: 1, containers: 1, containersKnown: true, fixed: ["2"], unfixed: false });
    data.hosts.push({ hostId: "offline", code: "vulnerability.host-offline" });
    expect(summarize(data).containersKnown).toBe(false);
  });
});

describe("advisory detail readability", () => {
  it("shows severity, score, KEV and EPSS badges and the summary before the description", () => {
    setAppLocale("en-US");
    const { container } = show();
    const badges = container.querySelector<HTMLElement>("[data-advisory-badges]")!;
    expect(within(badges).getByText("Critical").closest("[data-tone]")?.getAttribute("data-tone")).toBe("err");
    expect([within(badges).queryByText("CVSS 9.1") !== null, within(badges).queryByText("Known exploited") !== null, within(badges).queryByText("EPSS 42.13%") !== null]).toEqual([true, true, true]);
    const summary = container.querySelector("[data-advisory-summary]")!, description = screen.getByText("First paragraph.");
    expect(!!(summary.compareDocumentPosition(description) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    expect(within(summary as HTMLElement).queryByText("1 image · 1 container") !== null).toBe(true);
  });

  it("hides the KEV badge unless the advisory is known exploited", () => {
    setAppLocale("en-US");
    const data = rich(); data.hosts[0]!.detail!.advisory!.kev = false;
    const { container } = show(data);
    expect(within(container.querySelector<HTMLElement>("[data-advisory-badges]")!).queryByText("Known exploited") === null).toBe(true);
  });

  it("renders blank-line runs as separate paragraphs without empty gaps", () => {
    setAppLocale("en-US");
    const { container } = show();
    const description = container.querySelector("[data-advisory-description]")!;
    expect(Array.from(description.children, (p) => [p.tagName, p.textContent])).toEqual([["P", "First paragraph."], ["P", "Second paragraph."]]);
  });

  it("hides an empty CVSS version and keeps the vector apart from the score", () => {
    setAppLocale("en-US");
    show();
    expect(screen.queryByText("CVSS v2") === null).toBe(true);
    const vector = screen.getByText("CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:N");
    expect([vector.tagName, vector.previousElementSibling?.textContent]).toEqual(["CODE", "9.1"]);
  });

  it("keeps references collapsed and groups them by host when opened", async () => {
    setAppLocale("en-US");
    show();
    expect(screen.queryAllByRole("link").filter((l) => l.getAttribute("target") === "_blank").length).toBe(0);
    await userEvent.click(screen.getByRole("button", { name: "4 references" }));
    expect(within(screen.getByRole("region", { name: "a.example.com" })).getAllByRole("link").map((l) => l.textContent)).toEqual(["/one", "/two?x=1"]);
    expect(within(screen.getByRole("region", { name: "b.example.org" })).getAllByRole("link").length).toBe(1);
    expect(within(screen.getByRole("region", { name: "Other references" })).queryByText("javascript:example()") !== null).toBe(true);
  });

  it("hides the ignore reason until the operator starts an ignore and hides it again on cancel", async () => {
    setAppLocale("en-US");
    show();
    expect(screen.queryByLabelText("Reason (optional)") === null).toBe(true);
    const start = await screen.findByRole("button", { name: "Ignore…" });
    await waitFor(() => expect(start.hasAttribute("disabled")).toBe(false));
    await userEvent.click(start);
    const input = screen.getByLabelText("Reason (optional)");
    expect(document.activeElement === input).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("Reason (optional)") === null).toBe(true);
    expect(document.activeElement === screen.getByRole("button", { name: "Ignore…" })).toBe(true);
  });

  it("shows image tags without digests and keeps the full reference as the title", () => {
    setAppLocale("en-US");
    show();
    const labels = screen.getAllByText("example.com/app:1");
    expect([labels.length, labels.some((l) => l.getAttribute("title")?.includes("@sha256:"))]).toEqual([2, true]);
  });

  it("shows only the newest candidate run line", async () => {
    setAppLocale("en-US");
    const data = rich(), results = decodeCandidates(candidates);
    const run = { id: "r", activityId: "a", trigger: "manual" as const, status: "completed" as const, startedAt: new Date().toISOString(), targets: 1, scanned: 1, cached: 0, failed: 0, deferred: 0, intelligence: "available" as const };
    results.runs = [{ ...run, id: "r1", activityId: "a1" }, { ...run, id: "r2", activityId: "a2" }, { ...run, id: "r3", activityId: "a3" }];
    const adapter = createDemoAdapter();
    adapter.getCapability = async (operationId, resourceRef = { kind: "hub", id: "0" }) => ({ operationId, resourceRef, available: true });
    adapter.getVulnerabilityCandidates = vi.fn(async () => structuredClone(results));
    const { container } = renderWithApp(<AdvisoryContent data={data} hosts={new Map()} onRetry={() => {}} />, adapter);
    await waitFor(() => expect(container.querySelectorAll("[data-candidate-run]").length).toBeGreaterThan(0));
    expect(container.querySelectorAll("[data-candidate-run]").length).toBe(1);
    // Contrast (sandbox A7): the run's activity link must not use the primary link colour.
    const link = within(container.querySelector<HTMLElement>("[data-candidate-run]")!).getByRole("button", { name: "Activity" });
    expect([link.classList.contains("text-foreground"), link.classList.contains("text-primary")]).toEqual([true, false]);
  });

  it("is complete in German", async () => {
    setAppLocale("de");
    show();
    expect([screen.queryByText("Behoben in") !== null, screen.queryByText("1 Image · 1 Container") !== null]).toEqual([true, true]);
    await userEvent.click(screen.getByRole("button", { name: "4 Referenzen" }));
    expect(screen.queryByRole("region", { name: "Weitere Referenzen" }) !== null).toBe(true);
    expect(screen.queryByRole("button", { name: "Ignorieren…" }) !== null).toBe(true);
  });
});
