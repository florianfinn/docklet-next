// Source: docklet-next/issues/871
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 dialog and adapter proofs of the per-service preparation progress (B1.1, B1.4, B1.9).

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";
import { catalogs } from "@/app/i18n/catalog";
import { renderWithApp } from "@/test/render";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import { deferred } from "@/data/http/activity-reader.test-support";
import { response } from "@/data/http/runtime-commands.test-support";
import type { PreparationRow } from "@/data/http/update-preparation";
import { StackUpdateDialog } from "./stack-update-dialog";

const t = catalogs.de.common.stackUpdates;
const POLL_WAIT = { timeout: 4_000 };
const label: Record<PreparationRow["state"], string> = { waiting: t.preparationWaiting, checking: t.preparationChecking, update: t.preparationUpdate, current: t.preparationCurrent, failed: t.preparationFailed };
const answer = (services: PreparationRow[]) => response({ success: true, data: { available: services.length > 0, services } });

/** Holds every update POST and answers preparation reads from `rows(key)`. */
async function preparing(rows: (key: string, read: number) => Promise<Response> | Response) {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  const posts: { key: string; settle: ReturnType<typeof deferred<Response>> }[] = [];
  const reads: string[] = [];
  f.state.hold = (path, init) => {
    if (path.endsWith("/update") && init.method === "POST") {
      const settle = deferred<Response>();
      posts.push({ key: new Headers(init.headers).get("Idempotency-Key")!, settle });
      return settle.promise;
    }
    if (path.includes("/update-preparation/")) {
      const key = decodeURIComponent(path.split("/").at(-1)!); reads.push(key);
      return Promise.resolve(rows(key, reads.length));
    }
  };
  renderWithApp(<StackUpdateDialog stackId="direct~project" onClose={() => {}} />, f.adapter);
  const send = await screen.findByRole("button", { name: t.update });
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  return { f, send, posts, reads };
}
const refusal = () => response({ success: false, error: { code: "update.check-unavailable", message: "raw diagnostic" } }, 503);
const rowsText = () => within(screen.getByRole("list", { name: t.preparationList })).getAllByRole("listitem").map((item) => item.getAttribute("aria-label"));
const expectRows = (rows: PreparationRow[]) => expect(rowsText()).toEqual(rows.map(({ name, state }) => `${name}: ${label[state]}`));

// B1.1: an absent record (cold store, restart, older agent) keeps today's text and shows no list.
it("keeps the fallback text while the record is absent", async () => {
  const { send, posts, reads } = await preparing(() => answer([]));
  await userEvent.click(send);
  await waitFor(() => expect(reads.length).toBeGreaterThanOrEqual(2), POLL_WAIT);
  expect(reads.every((key) => key === posts[0]!.key)).toBe(true);
  expect(screen.getByRole("status").textContent).toBe(t.preparingUpdate);
  expect(screen.queryByRole("list", { name: t.preparationList }) === null).toBe(true);
  posts[0]!.settle.resolve(refusal());
  await screen.findByRole("alert");
});

// Polling starts after one second and reads the key of the attempt the dialog sent.
it("lists the selected services with their check states while the start request is pending", async () => {
  const rows: PreparationRow[] = [{ name: "app", state: "update" }, { name: "db", state: "checking" }, { name: "cache", state: "waiting" }];
  const { send, posts, reads } = await preparing((key) => key === posts[0]?.key ? answer(rows) : response({ success: false }, 404));
  const started = performance.now();
  await userEvent.click(send);
  await screen.findByRole("list", { name: t.preparationList }, POLL_WAIT);
  expect(performance.now() - started).toBeGreaterThanOrEqual(900);
  expect(reads[0]).toBe(posts[0]!.key);
  expectRows(rows);
  expect(screen.getByRole("status").textContent).toBe(t.preparingUpdate);
  posts[0]!.settle.resolve(refusal());
  await screen.findByRole("alert");
});

// B1.4: a refusal after the last poll reads once more and marks the failing service.
it("reads once more after a refusal and shows the failed service", async () => {
  let refused = false;
  const checking: PreparationRow[] = [{ name: "app", state: "checking" }, { name: "db", state: "waiting" }];
  const failed: PreparationRow[] = [{ name: "app", state: "failed" }, { name: "db", state: "waiting" }];
  const { send, posts, reads } = await preparing(() => answer(refused ? failed : checking));
  await userEvent.click(send);
  await screen.findByRole("list", { name: t.preparationList }, POLL_WAIT);
  expectRows(checking);
  const before = reads.length;
  refused = true;
  posts[0]!.settle.resolve(refusal());
  await screen.findByRole("alert");
  await waitFor(() => expectRows(failed));
  expect(reads.length).toBe(before + 1);
});

// B1.4: a late answer for an earlier attempt never replaces the current attempt's rows.
it("drops a late progress answer of an earlier attempt", async () => {
  const late = deferred<Response>(), staleDelivered = deferred<void>();
  const current: PreparationRow[] = [{ name: "app", state: "checking" }];
  const stale: PreparationRow[] = [{ name: "app", state: "failed" }, { name: "db", state: "failed" }];
  // The current attempt answers once and then stays pending, so nothing overwrites a stale answer.
  const { f, send, posts, reads } = await preparing((key, read) => key === posts[0]?.key ? late.promise : read === 2 ? answer(current) : new Promise<Response>(() => {}));
  const original = f.adapter.readUpdatePreparation!;
  f.adapter.readUpdatePreparation = async (...args) => {
    const result = await original(...args);
    if (result?.key === posts[0]!.key) staleDelivered.resolve();
    return result;
  };
  await userEvent.click(send);
  await waitFor(() => expect(reads.length).toBe(1), POLL_WAIT);
  posts[0]!.settle.resolve(refusal());
  await screen.findByRole("alert");
  await waitFor(() => expect(send.hasAttribute("disabled")).toBe(false));
  await userEvent.click(send);
  await waitFor(() => expect(posts.length).toBe(2));
  expect(posts[1]!.key === posts[0]!.key).toBe(false);
  await screen.findByRole("list", { name: t.preparationList }, POLL_WAIT);
  expectRows(current);
  late.resolve(answer(stale));
  await staleDelivered.promise;
  await act(async () => {});
  expectRows(current);
  posts[1]!.settle.resolve(refusal());
});

// B1.9: the producer's record (early selected failure, later success, unselected failure omitted)
// reaches the dialog unchanged; the refusal text stays as today.
it("shows only the failing selected service as failed next to the refusal", async () => {
  let refused = false;
  const producer: PreparationRow[] = [{ name: "app", state: "failed" }, { name: "db", state: "current" }];
  const { send, posts } = await preparing(() => answer(refused ? producer : [{ name: "app", state: "checking" }, { name: "db", state: "waiting" }]));
  await userEvent.click(send);
  await screen.findByRole("list", { name: t.preparationList }, POLL_WAIT);
  refused = true;
  posts[0]!.settle.resolve(refusal());
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toContain(catalogs.de.images.errors["update_check-unavailable"]);
  await waitFor(() => expectRows(producer));
  expect(screen.queryByText("side") === null).toBe(true);
  expect(within(screen.getByRole("list", { name: t.preparationList })).getAllByText(t.preparationFailed)).toHaveLength(1);
});

// The adapter exposes only the key of the attempt it actually sent; joined calls share it.
it("reads the progress of the actual attempt key, shared by a joined call", async () => {
  const f = updateFixture(); await f.adapter.getCurrentUser();
  const held = deferred<Response>(), sent = deferred<string>();
  const reads: string[] = [];
  f.state.hold = (path, init) => {
    if (path.endsWith("/update") && init.method === "POST") { sent.resolve(new Headers(init.headers).get("Idempotency-Key")!); return held.promise; }
    if (path.includes("/update-preparation/")) { reads.push(decodeURIComponent(path.split("/").at(-1)!)); return Promise.resolve(answer([{ name: "app", state: "checking" }])); }
  };
  const input = { expectedRevision: "c".repeat(64) };
  expect(await f.adapter.readUpdatePreparation!("direct~project", input)).toBe(undefined);
  expect(reads).toHaveLength(0);
  const first = f.adapter.installStackUpdates("direct~project", input);
  const joined = f.adapter.installStackUpdates("direct~project", { ...input });
  const key = await sent.promise;
  const read = await f.adapter.readUpdatePreparation!("direct~project", { ...input });
  expect(read?.key).toBe(key);
  expect(read?.preparation.services).toEqual([{ name: "app", state: "checking" }]);
  expect(reads).toEqual([key]);
  expect(await f.adapter.readUpdatePreparation!("direct~project", { ...input, services: ["app"] })).toBe(undefined);
  held.resolve(refusal());
  await expect(first).rejects.toBeDefined();
  await expect(joined).rejects.toBeDefined();
  expect(f.writes().filter((write) => write.path.endsWith("/update"))).toHaveLength(1);
  expect((await f.adapter.readUpdatePreparation!("direct~project", input))?.key).toBe(key);
});
