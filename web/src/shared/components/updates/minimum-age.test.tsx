// Source: docklet-next/issues/680
// Revision: e962f0fe4ab031f8e375d54e9988de3f1c1e8209
// Retrieved: 2026-11-27
// License: Apache-2.0
// Deviations: Original minimum image age web consumer and regression coverage.

import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { setAppLocale } from "@/app/i18n/locale-store";
import type { components } from "@/api/generated/schema";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { envelope, response } from "@/data/http/runtime-commands.test-support";
import { policy } from "@/data/http/update-decoders";
import { renderWithApp } from "@/test/render";
import { ConnectedUpdatesSection } from "@/features/settings/sections/ConnectedUpdatesSection";
import { ContainerUpdates } from "@/features/containers/ContainerUpdates";
import type { ContainerInfo } from "@/domain/model";
import { LiveStackUpdates } from "./live-stack-updates";
import { JobUpdateOutcomes } from "./job-update-outcomes";
import { PolicyCandidates } from "./policy-candidates";
import { renderRun } from "@/data/message-code";
import { mapActivityDetail } from "@/data/http/map-dto";

const manifest = `sha256:${"a".repeat(64)}`, eligibleAt = "2026-12-01T03:00:00Z";
const hubZone = "America/New_York";
const settings = (age: string, notify = "false"): components["schemas"]["SettingsPublicSetting"][] => [
  { key: "effectiveTimeZone", type: "string", value: hubZone },
  { key: "updateCheckInterval", type: "select", value: "12h" },
  { key: "updateNotify", type: "boolean", value: notify },
  { key: "updateMinimumAgeDays", type: "number", value: age },
];
const ageMessages = {
  "en-US": {
    "update.minimum-age": "The scheduled update is held back: the image is younger than the minimum age, or its age is unknown.",
    "update.minimum-age-young": "The scheduled update is held back: the image is younger than the minimum age.",
    "update.minimum-age-unknown": "The scheduled update is held back: the image's age is unknown, so it waits as if it were too young.",
    "update.minimum-age-agent": "The scheduled update is held back: the host's agent is too old to check the minimum image age. Update the agent.",
  },
  de: {
    "update.minimum-age": "Das geplante Update wird zurückgehalten: Das Image ist jünger als das Mindestalter oder sein Alter ist unbekannt.",
    "update.minimum-age-young": "Das geplante Update wird zurückgehalten: Das Image ist jünger als das Mindestalter.",
    "update.minimum-age-unknown": "Das geplante Update wird zurückgehalten: Das Alter des Images ist unbekannt, daher wartet es wie bei einem zu jungen Image.",
    "update.minimum-age-agent": "Das geplante Update wird zurückgehalten: Der Agent des Hosts ist zu alt, um das Mindestalter zu prüfen. Aktualisiere den Agent.",
  },
} as const;
const ageReasons = Object.keys(ageMessages.de) as (keyof typeof ageMessages.de)[];

afterEach(() => setAppLocale("de"));
for (const locale of ["en-US", "de"] as const) {
  for (const kind of ["stack", "container"] as const) {
    it.each([
      { known: true, days: "2", mode: "scheduled" }, { known: false, days: "2", mode: "scheduled" },
      { known: false, days: "0", mode: "scheduled" }, { known: true, days: "0", mode: "scheduled" }, { known: false, days: "2", mode: "check" },
    ] as const)(`${locale} ${kind} HTTP policy age (known=$known, days=$days, mode=$mode)`, async ({ known, days, mode }) => {
      setAppLocale(locale); const f = updateFixture(); const original = f.fetcher.getMockImplementation()!;
      f.fetcher.mockImplementation(async (input, init = {}) => String(input).endsWith("/settings") ? response(Object.entries({ effectiveTimeZone: "UTC", updateCheckInterval: "12h", updateNotify: "false", updateMinimumAgeDays: days }).map(([key, value]) => ({ key, value }))) : original(input, init));
      await f.adapter.getCurrentUser();
      f.state.policy.targetKind = kind;
      f.state.policy.mode = mode;
      if (mode === "scheduled") f.state.policy.window = { kind: "daily", time: "04:00" };
      Object.assign(f.state.policy.candidates[0]!, known ? { manifest, eligibleAt } : {});
      // The standalone consumer uses the name-based policy id, separate from its container id.
      const c = { id: "direct~example-id", hostId: "direct", name: "project", origin: "standalone", image: { repository: "example", tag: "1" }, update: { state: "unchecked" } } as ContainerInfo;
      renderWithApp(kind === "stack" ? <LiveStackUpdates stackId="direct~project" /> : <ContainerUpdates c={c} select={() => {}} />, f.adapter);
      await screen.findByRole("combobox");
      const texts = catalogs[locale].common.stackUpdates, formatted = new Intl.DateTimeFormat(locale, { timeZone: "UTC", dateStyle: "medium", timeStyle: "short" }).format(new Date(eligibleAt));
      const waits = texts.waitsUntil.replace("{date}", formatted), shown = () => document.body.textContent ?? "";
      if (days === "0" || mode === "check") {
        // Setting 0 and check-only policies keep the view unchanged: no age text for any candidate shape.
        if (mode === "scheduled") await waitFor(() => expect(f.fetcher.mock.calls.some(([input]) => String(input).endsWith("/settings"))).toBe(true));
        await new Promise((resolve) => setTimeout(resolve, 0));
        expect(shown().includes(waits) || shown().includes(texts.ageUnknown)).toBe(false);
      } else if (known) {
        await waitFor(() => expect(shown().includes(waits)).toBe(true));
        expect(shown().includes(texts.ageUnknown)).toBe(false);
      } else await waitFor(() => expect(shown().includes(texts.ageUnknown)).toBe(true));
    });
  }
  it(`${locale} settings saves and reads minimum age, rejects invalid input and refreshes policies`, async () => {
    setAppLocale(locale); const f = updateFixture(); const original = f.fetcher.getMockImplementation()!;
    let age = "0", policyReads = 0, settingsWrites = 0;
    f.fetcher.mockImplementation(async (input, init = {}) => {
      if (String(input).endsWith("/settings")) {
        if (init.method === "PUT") { settingsWrites++; age = JSON.parse(String(init.body)).updateMinimumAgeDays; }
        return response(Object.entries({ effectiveTimeZone: "UTC", updateCheckInterval: "12h", updateNotify: "false", updateMinimumAgeDays: age }).map(([key, value]) => ({ key, value })));
      }
      if (String(input).endsWith("/policies")) policyReads++;
      return original(input, init);
    });
    await f.adapter.getCurrentUser(); renderWithApp(<ConnectedUpdatesSection />, f.adapter);
    const input = await screen.findByRole("spinbutton", { name: catalogs[locale].settings.updates.minimumAge });
    expect((input as HTMLInputElement).value).toBe("0");
    const user = userEvent.setup();
    await user.clear(input); await user.type(input, "91");
    const save = screen.getByRole("button", { name: locale === "de" ? "Speichern" : "Save" });
    expect(input.getAttribute("aria-invalid")).toBe("true");
    await user.click(save); expect(age).toBe("0");
    await user.clear(input); await user.type(input, "1.5"); expect(input.getAttribute("aria-invalid")).toBe("true");
    await user.click(save); expect(age).toBe("0");
    await user.clear(input); await user.type(input, "2");
    await waitFor(() => expect(save.hasAttribute("disabled")).toBe(false));
    const before = policyReads;
    await user.click(save);
    await waitFor(() => expect(settingsWrites).toBe(1));
    expect(age).toBe("2");
    await waitFor(() => expect(policyReads > before).toBe(true));
    expect((await f.adapter.getUpdateSettings!()).minimumAgeDays).toBe(2);
    expect(document.body.textContent).toContain(catalogs[locale].settings.updates.minimumAgeHelp);
  });
  it.each(ageReasons)(`${locale} job target renders the skipped outcome for %s`, async (code) => {
    setAppLocale(locale); const f = updateFixture(); const original = f.fetcher.getMockImplementation()!;
    const outcomeRun = {
      id: "example-job", jobId: "update-window:direct", environmentId: "0",
      status: "skipped", trigger: "scheduled", createdAt: eligibleAt, updatedAt: eligibleAt, attemptCount: 1,
      remoteDeliveryAttempted: false, remoteAccepted: false, remoteSettled: false,
      outcome: { status: "skipped", targets: [{ id: "direct~stack~project", status: "skipped", code, message: code, environmentId: "direct", resourceType: "stack", targetKind: "stack", targetId: "project" }] },
    } satisfies components["schemas"]["SchedulerRun"];
    f.fetcher.mockImplementation(async (input, init = {}) => String(input).endsWith("/jobs/update-window%3Adirect/runs/example-job") ? response(outcomeRun) : original(input, init));
    await f.adapter.getCurrentUser();
    const at = eligibleAt;
    const run = renderRun(mapActivityDetail({ activity: { id: "example", type: "job_run", environmentId: "0", status: "success", startedAt: at, createdAt: at, metadata: { jobId: "update-window:direct", runId: "example-job" } }, messages: [], output: [], stepTrace: [], outputTruncated: false }), locale);
    renderWithApp(<JobUpdateOutcomes run={run} />, f.adapter);
    const badge = await screen.findByText(catalogs[locale].activity.jobStep.skipped);
    const target = badge.closest('[data-job-target="direct~stack~project"]');
    expect(target?.textContent).toContain(ageMessages[locale][code]);
  });
}
it("rejects malformed manifest and eligible date, preserves missing fields for older agents", () => {
  const f = updateFixture(), raw = structuredClone(f.state.policy);
  expect(policy(raw, "direct", "project").candidates[0]!.manifest).toBeUndefined();
  Object.assign(raw.candidates[0]!, { manifest: "native-key", eligibleAt });
  expect(() => policy(raw, "direct", "project")).toThrow();
  Object.assign(raw.candidates[0]!, { manifest, eligibleAt: "invalid" });
  expect(() => policy(raw, "direct", "project")).toThrow();
});
it.each(["abc", "-1", "91", "1.5", "5\n", "0x5"])("reads invalid minimum-age setting %j without failing the section", async (value) => {
  const f = updateFixture(); const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init = {}) => String(input).endsWith("/settings") ? response(settings(value)) : original(input, init));
  await expect(f.adapter.getUpdateSettings!()).resolves.toMatchObject({ minimumAgeDays: NaN, interval: "12h", notify: false });
});

it.each(["abc", "-1", "91", "+5"])("shows and repairs the saved minimum age %s", async (saved) => {
  setAppLocale("en-US");
  const f = updateFixture(); const original = f.fetcher.getMockImplementation()!;
  let age = saved, notify = "false";
  const writes: components["schemas"]["SettingsUpdate"][] = [];
  f.fetcher.mockImplementation(async (input, init = {}) => {
    if (!String(input).endsWith("/settings")) return original(input, init);
    if (init.method === "PUT") {
      const body = JSON.parse(String(init.body)) as components["schemas"]["SettingsUpdate"];
      writes.push(body);
      age = body.updateMinimumAgeDays ?? age;
      notify = body.updateNotify ?? notify;
      return envelope(settings(age, notify).map((setting) => ({ ...setting, isPublic: false })));
    }
    return response(settings(age, notify));
  });
  await f.adapter.getCurrentUser();
  renderWithApp(<ConnectedUpdatesSection />, f.adapter);
  const t = catalogs["en-US"].settings.updates, user = userEvent.setup();
  const input = await screen.findByRole<HTMLInputElement>("spinbutton", { name: t.minimumAge });
  if (saved === "+5") {
    expect(input.value).toBe("5");
    expect(input.getAttribute("aria-invalid")).toBe("false");
    expect(screen.queryByText(t.minimumAgeSavedInvalid)).toBeNull();
    return;
  }
  expect(input.value).toBe("");
  expect(input.getAttribute("aria-invalid")).toBe("true");
  expect(within(input.parentElement!).getByText(t.minimumAgeSavedInvalid).textContent).toBe(t.minimumAgeSavedInvalid);

  await user.click(screen.getByRole("switch", { name: t.notify }));
  await user.click(screen.getByRole("button", { name: catalogs["en-US"].settings.form.save }));
  await screen.findByText(catalogs["en-US"].settings.form.invalid);
  expect(writes).toHaveLength(0);
  expect(age).toBe(saved);

  await user.type(input, "5");
  expect(screen.getByText(t.minimumAgeSavedInvalid).textContent).toBe(t.minimumAgeSavedInvalid);
  await user.click(screen.getByRole("button", { name: catalogs["en-US"].settings.form.save }));
  await screen.findByText(catalogs["en-US"].settings.form.clean);
  await waitFor(() => expect(screen.queryByText(t.minimumAgeSavedInvalid)).toBeNull());
  expect(writes).toEqual([{ updateCheckInterval: "12h", updateNotify: "true", updateMinimumAgeDays: "5" }]);
  expect(input.value).toBe("5");
  expect(input.getAttribute("aria-invalid")).toBe("false");
});

it("keeps the candidate age visible when the saved setting is invalid", async () => {
  setAppLocale("en-US");
  const f = updateFixture(); const original = f.fetcher.getMockImplementation()!;
  f.fetcher.mockImplementation(async (input, init = {}) => String(input).endsWith("/settings") ? response(settings("abc")) : original(input, init));
  Object.assign(f.state.policy.candidates[0]!, { manifest, eligibleAt });
  await f.adapter.getCurrentUser();
  renderWithApp(<PolicyCandidates policy={{ ...f.state.policy, mode: "scheduled", window: { kind: "daily", time: "04:00" } }} timeZone={hubZone} />, f.adapter);
  const expected = catalogs["en-US"].common.stackUpdates.waitsUntil.replace("{date}", "Nov 30, 2026, 10:00 PM");
  expect((await screen.findByText((text) => text.includes(expected))).textContent).toContain(expected);
});

it("renders the young-image reason from the saved policy outcome", async () => {
  setAppLocale("en-US");
  const f = updateFixture();
  f.state.policy.mode = "scheduled";
  f.state.policy.window = { kind: "daily", time: "04:00" };
  f.state.policy.applyCheckedAt = eligibleAt;
  f.state.policy.applyCode = "update.minimum-age-young";
  await f.adapter.getCurrentUser();
  renderWithApp(<LiveStackUpdates stackId="direct~project" />, f.adapter);
  const message = ageMessages["en-US"]["update.minimum-age-young"];
  expect((await screen.findByText((text) => text.endsWith(message))).textContent).toContain(message);
});
