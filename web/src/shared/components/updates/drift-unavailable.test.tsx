// Source: docklet-next/issues/533
// Revision: 0d33ae7214e30b00fd553588901c7c2a3ea3a50a
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 drift-unavailable and truncated drift confirmations from producer-shaped project rows (BW1.10, BW2.4).

import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { useQueryClient } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { queryKeys } from "@/data/query-keys";
import { validStackDeployOptions } from "@/data/http/runtime-commands";
import { setAppLocale } from "@/app/i18n/locale-store";
import { renderWithApp } from "@/test/render";
import { useStackCommands } from "@/shared/hooks/use-stack-commands";
import type { Stack } from "@/domain/model";
import { ImageDriftController } from "./image-drift";
import { clearSentStackRequests, imageDriftIntents, partitionDriftedDeploy, rememberStackRequest, requestImageDriftConfirmation } from "./image-drift-request";
import { confirmDriftedBulk } from "./bulk-drift";
import { FULL_SET_DIGEST, TRUNCATED_REFS, UNAVAILABLE_DIGEST, producedStack, truncatedRow, unavailable } from "./drift-unavailable.test-support";

afterEach(() => { cleanup(); clearSentStackRequests(); imageDriftIntents.clear(); setAppLocale("de"); });

const EN = "Docklet could not check whether the running images differ from the Compose file: ";
const DE = "Docklet konnte nicht prüfen, ob die laufenden Images von der Compose-Datei abweichen: ";
const EN_RISK = " Deploying may replace a pinned running image.", DE_RISK = " Ein Deploy kann ein fest gepinntes laufendes Image ersetzen.";

function Publish({ stackId, code }: { stackId: string; code: string }) {
  const client = useQueryClient();
  return <button onClick={() => client.setQueryData(["actions"], [{ id: "refused-run", status: "failed", stackId, lifecycleCode: code, runtime: { currentIntent: true } }])}>Publish refusal</button>;
}

it.each([
  ["en-US", unavailable("compose-file", "compose.yaml"), `${EN}compose.yaml could not be read.${EN_RISK}`, "Deploy anyway"],
  ["de", unavailable("compose-file", "sub/compose.yaml"), `${DE}sub/compose.yaml konnte nicht gelesen werden.${DE_RISK}`, "Trotzdem deployen"],
  ["en-US", unavailable("compose-file"), `${EN}the Compose file could not be read.${EN_RISK}`, "Deploy anyway"],
  ["en-US", unavailable("compose-file", "/srv/private/compose.yaml"), `${EN}the Compose file could not be read.${EN_RISK}`, "Deploy anyway"],
  ["en-US", unavailable("baseline"), `${EN}the stored update baseline could not be read.${EN_RISK}`, "Deploy anyway"],
  ["de", unavailable("baseline"), `${DE}Die gespeicherte Update-Baseline konnte nicht gelesen werden.${DE_RISK}`, "Trotzdem deployen"],
  ["en-US", unavailable("containers"), `${EN}the running containers could not be read.${EN_RISK}`, "Deploy anyway"],
  ["de", unavailable("containers"), `${DE}Die laufenden Container konnten nicht gelesen werden.${DE_RISK}`, "Trotzdem deployen"],
] as const)("a drift-unavailable refusal reopens on the stack read and confirms with its digest (%s %#)", async (locale, info, text, confirm) => {
  setAppLocale(locale);
  const adapter = createDemoAdapter(), stack = producedStack(info);
  const read = vi.spyOn(adapter, "getStack").mockResolvedValue(stack);
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("new-run");
  rememberStackRequest(stack.id, "start", { pullPolicy: "never" });
  renderWithApp(<><ImageDriftController /><Publish stackId={stack.id} code="compose.drift-unavailable" /></>, adapter);
  fireEvent.click(screen.getByRole("button", { name: "Publish refusal" }));
  const dialog = await screen.findByRole("alertdialog");
  expect(read).toHaveBeenCalledWith(stack.id);
  expect(screen.getByRole("status").textContent).toBe(text);
  expect(dialog.textContent?.includes("/srv/private")).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: confirm }));
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith(stack.id, "start", { pullPolicy: "never", driftUnavailableAccepted: UNAVAILABLE_DIGEST }));
});

it("cancel sends nothing; drift rows of the same stack stay in the one dialog and confirm together", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  renderWithApp(<ImageDriftController />, adapter);
  requestImageDriftConfirmation({ stack: producedStack(unavailable("baseline")), command: "redeploy" });
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(deploy).not.toHaveBeenCalled();

  const both = producedStack({ ...unavailable("baseline"), serviceUpdates: { app: { imageRef: "example.com/app:${TAG}", runningImageRefs: ["example.com/app:2"] } } });
  requestImageDriftConfirmation({ stack: both, command: "redeploy" });
  const dialog = await screen.findByRole("alertdialog");
  expect(dialog.textContent?.includes("example.com/app:2")).toBe(true);
  expect(dialog.textContent?.includes(`${EN}the stored update baseline could not be read.`)).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Deploy with definition images" }));
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith(both.id, "redeploy", { imageDriftAccepted: [{ service: "app", runningImageRefs: ["example.com/app:2"] }], driftUnavailableAccepted: UNAVAILABLE_DIGEST }));
});

it("a stack command on a stack whose drift check is unavailable asks first, then sends the digest", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter(), stack = producedStack(unavailable("containers"));
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  function Run() {
    const client = useQueryClient(), commands = useStackCommands();
    return <button onClick={() => { client.setQueryData(queryKeys.stack(stack.id), stack); void commands.run(stack.id, "redeploy"); }}>Redeploy</button>;
  }
  renderWithApp(<><ImageDriftController /><Run /></>, adapter);
  fireEvent.click(screen.getByRole("button", { name: "Redeploy" }));
  await screen.findByRole("alertdialog");
  expect(deploy).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Deploy anyway" }));
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith(stack.id, "redeploy", { driftUnavailableAccepted: UNAVAILABLE_DIGEST }));
});

it("bulk deploy confirms a drift-unavailable stack; a cancel is skipped with the new code", async () => {
  setAppLocale("en-US");
  const adapter = createDemoAdapter();
  const one: Stack = { ...producedStack(unavailable("baseline")), id: "direct~one", name: "one" }, two: Stack = { ...producedStack(unavailable("containers")), id: "direct~two", name: "two" };
  const plain: Stack = { ...producedStack(), id: "direct~plain", name: "plain" };
  const items = [one, plain, two].map((stack) => ({ id: stack.id, name: stack.name, host: "Example host", kind: "stack" as const }));
  const { run, drifted } = partitionDriftedDeploy("redeploy", items, [one, plain, two]);
  expect(run.map((item) => item.id)).toEqual(["direct~plain"]);
  expect(drifted.map((stack) => stack.id)).toEqual(["direct~one", "direct~two"]);
  vi.spyOn(adapter, "getCapability").mockImplementation(async (operationId, resourceRef) => ({ operationId, resourceRef: resourceRef!, available: true }));
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run-one");
  renderWithApp(<ImageDriftController />, adapter);
  const done = confirmDriftedBulk(adapter, "redeploy", drifted, items);
  await screen.findByRole("alertdialog");
  fireEvent.click(screen.getByRole("button", { name: "Deploy anyway" }));
  await waitFor(() => expect(screen.getByRole("status").textContent?.includes("running containers")).toBe(true));
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  let results: Awaited<typeof done>;
  await act(async () => { results = await done; });
  expect(deploy).toHaveBeenCalledExactlyOnceWith("direct~one", "redeploy", { driftUnavailableAccepted: UNAVAILABLE_DIGEST });
  expect(results!.map(({ id, outcome, code }) => ({ id, outcome, code }))).toEqual([{ id: "direct~one", outcome: "started", code: undefined }, { id: "direct~two", outcome: "skipped", code: "compose.drift-unavailable" }]);
});

it.each(["en-US", "de"] as const)("%s truncated drift with the full-set digest confirms and sends it; without it stays remedy-only (BW2.4)", async (locale) => {
  setAppLocale(locale);
  const adapter = createDemoAdapter();
  const deploy = vi.spyOn(adapter, "runStackCommand").mockResolvedValue("run");
  const confirm = locale === "de" ? "Mit Images aus der Definition deployen" : "Deploy with definition images", cancel = locale === "de" ? "Abbrechen" : "Cancel";
  renderWithApp(<ImageDriftController />, adapter);

  const legacy = producedStack(truncatedRow(false));
  expect(legacy.services[0]!.update.runningImageRefsDigest).toBeUndefined();
  requestImageDriftConfirmation({ stack: legacy, command: "redeploy" });
  expect((await screen.findByRole("alertdialog")).textContent?.includes(locale === "de" ? "mehr als vier" : "More than four")).toBe(true);
  expect(screen.queryByRole("button", { name: confirm }) === null).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: cancel }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());

  const current = producedStack(truncatedRow(true));
  requestImageDriftConfirmation({ stack: current, command: "redeploy" });
  const dialog = await screen.findByRole("alertdialog");
  expect(dialog.textContent?.includes(`${TRUNCATED_REFS.join(", ")} …`)).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: confirm }));
  await waitFor(() => expect(deploy).toHaveBeenCalledExactlyOnceWith(current.id, "redeploy", { imageDriftAccepted: [{ service: "app", runningImageRefs: TRUNCATED_REFS, runningImageRefsDigest: FULL_SET_DIGEST }] }));
});

it("the producer projection drops a malformed digest and an unsafe file", () => {
  expect(producedStack({ driftUnavailable: { reason: "baseline", digest: "not-a-digest" } }).driftUnavailable).toBeUndefined();
  expect(producedStack(unavailable("compose-file", "../outside/compose.yaml")).driftUnavailable).toEqual({ reason: "compose-file", digest: UNAVAILABLE_DIGEST });
  expect(producedStack(unavailable("compose-file", "compose.yaml")).driftUnavailable).toEqual({ reason: "compose-file", file: "compose.yaml", digest: UNAVAILABLE_DIGEST });
  expect(producedStack({ serviceUpdates: { app: { imageRef: "example.com/app:${TAG}", runningImageRefs: TRUNCATED_REFS, runningImageRefsTruncated: true, runningImageRefsDigest: "short" } } }).services[0]!.update.runningImageRefsDigest).toBeUndefined();
});

it("the deploy option validator accepts the consent keys only with SHA-256 digests", () => {
  expect(validStackDeployOptions({ driftUnavailableAccepted: UNAVAILABLE_DIGEST })).toBe(true);
  expect(validStackDeployOptions({ pullPolicy: "build", imageDriftAccepted: [{ service: "app", runningImageRefs: TRUNCATED_REFS, runningImageRefsDigest: FULL_SET_DIGEST }], driftUnavailableAccepted: UNAVAILABLE_DIGEST })).toBe(true);
  expect(validStackDeployOptions({ driftUnavailableAccepted: "ABC" })).toBe(false);
  expect(validStackDeployOptions({ imageDriftAccepted: [{ service: "app", runningImageRefs: TRUNCATED_REFS, runningImageRefsDigest: "x" }] })).toBe(false);
  expect(validStackDeployOptions({ driftUnavailable: UNAVAILABLE_DIGEST } as never)).toBe(false);
});
