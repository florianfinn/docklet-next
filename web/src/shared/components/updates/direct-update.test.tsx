// Source: docklet-next/docs/design/updates-ui.md
// Revision: a6a8d59131b85c6b66fcbdfc659d72105c8cf5f3
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proofs that one clean pending update starts from the hover card and every other case opens the dialog.

import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { afterEach, expect, it } from "vitest";
import { toast } from "sonner";
import { catalogs } from "@/app/i18n/catalog";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { deferred } from "@/data/http/activity-reader.test-support";
import { response } from "@/data/http/runtime-commands.test-support";
import { updateFixture } from "@/data/http/stack-updates.test-support";
import type { Stack, UpdateInfo } from "@/domain/model";
import { useStack } from "@/data/queries";
import { queryKeys } from "@/data/query-keys";
import { useStackCommands } from "@/shared/hooks/use-stack-commands";
import { renderWithApp } from "@/test/render";
import { StackUpdateDialogController } from "./stack-update-dialog";

const t = catalogs.de.common.stackUpdates;
const image = { repository: "example", tag: "latest" };
const pending: UpdateInfo = { state: "rebuild", current: image, latest: { ...image, published: "2026-12-21T00:00:00Z" }, registry: "docker.io", checkedAt: "2026-12-25T00:00:00Z" };
const current: UpdateInfo = { state: "current", current: image, registry: "docker.io", checkedAt: "2026-12-25T00:00:00Z" };
const version = (tag: string): UpdateInfo => ({ state: "version", current: { ...image, tag: "1.0.0" }, latest: { ...image, tag, version: tag }, level: "minor", registry: "docker.io", checkedAt: "2026-12-25T00:00:00Z" });
const loading = () => toast.getToasts().filter((row) => "type" in row && row.type === "loading").map((row) => "title" in row ? row.title : undefined);

function Start({ stack }: { stack: Stack }) {
  const cmd = useStackCommands();
  return <button onClick={() => void cmd.startUpdates(stack)}>start {stack.name}</button>;
}

/** `listed` is what the row shows, `fresh` what the stack read answers after the click. */
async function setup(listed: UpdateInfo[], fresh = listed, names = ["project"]) {
  const f = updateFixture();
  const demo = await createDemoAdapter().getStack("media");
  const stack = (id: string, updates: UpdateInfo[]) => ({ ...demo, id, name: id.split("~")[1]!, driftUnavailable: undefined, services: updates.map((update, i) => ({ ...demo.services[0]!, name: `app${i}`, update })) });
  f.adapter.getStack = async (id) => stack(id, fresh);
  await f.adapter.getCurrentUser();
  const view = renderWithApp(<>{names.map((name) => <Start key={name} stack={stack(`direct~${name}`, listed)} />)}<StackUpdateDialogController /></>, f.adapter);
  const updates = () => f.writes().filter((w) => w.path.endsWith("/update"));
  return { f, updates, ...view };
}
afterEach(() => { toast.dismiss(); });

it("starts a single pending update without a dialog and sends it once", async () => {
  const { f, updates } = await setup([pending, current]);
  const post = deferred<Response>();
  f.state.hold = (path, init) => path.endsWith("/update") && init.method === "POST" ? post.promise : undefined;
  const button = screen.getByRole("button", { name: "start project" });
  await userEvent.click(button);
  await userEvent.click(button);
  await waitFor(() => expect(updates()).toHaveLength(1));
  expect(JSON.parse(String(updates()[0]!.init.body))).toEqual({ expectedRevision: f.state.baseline.savedRevision });
  expect(loading()).toEqual([t.startingUpdate.replace("{name}", "project")]);
  expect(screen.queryByRole("dialog") === null).toBe(true);
  await act(async () => { post.resolve(response({ success: false, error: { code: "update.check-unavailable", message: "raw diagnostic" } }, 503)); });
  // A refusal must not vanish with the toast.
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).queryByRole("alert") !== null).toBe(true);
  expect(loading()).toEqual([]);
  expect(updates()).toHaveLength(1);
});

it("closes silently once the host accepted the update", async () => {
  const { updates } = await setup([pending]);
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await waitFor(() => expect(updates()).toHaveLength(1));
  await waitFor(() => expect(loading()).toEqual([]));
  expect(screen.queryByRole("dialog") === null).toBe(true);
});

it("keeps every start when stacks are updated in quick succession and the page changes", async () => {
  const { f, updates, router } = await setup([pending], [pending], ["project", "second"]);
  // The first start is still reading its baseline when the second one begins.
  const gate = deferred<void>(), read = f.adapter.getUpdateBaseline!;
  f.adapter.getUpdateBaseline = async (id) => { if (id.endsWith("project")) await gate.promise; return read(id); };
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await userEvent.click(screen.getByRole("button", { name: "start second" }));
  await act(async () => { await router.navigate("/?elsewhere=1"); });
  await waitFor(() => expect(updates()).toHaveLength(1));
  await act(async () => { gate.resolve(); });
  await waitFor(() => expect(updates().map((w) => w.path.includes("second")).sort()).toEqual([false, true]));
});

it.each([
  ["several updates are listed", [pending, pending], [pending, pending]],
  ["the fresh read lists another set", [pending], [pending, pending]],
  ["another service became the only update", [pending, current], [current, pending]],
  ["the target build changed", [pending], [{ ...pending, latest: { ...image, published: "2026-12-24T00:00:00Z" } }]],
  ["the target version changed", [version("1.1.0")], [version("1.2.0")]],
  ["the host answered the fresh read with retained data", [pending], [{ ...pending, stale: true }]],
  ["the fresh read reports drift", [pending], [{ ...pending, runningImageRefs: ["example:2"] }]],
])("opens the dialog and sends nothing when %s", async (_, listed, fresh) => {
  const { updates } = await setup(listed as UpdateInfo[], fresh as UpdateInfo[]);
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  const dialog = await screen.findByRole("dialog");
  await within(dialog).findByRole("list", { name: t.serviceResults });
  expect(updates()).toHaveLength(0);
});

it("opens the dialog when the baseline refuses the update", async () => {
  const { f, updates } = await setup([pending]);
  f.state.baseline = { ...f.state.baseline, available: false, code: "update.baseline-unavailable" };
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await screen.findByRole("dialog");
  expect(updates()).toHaveLength(0);
});

/** The open hover card: it has already read the stack when the click comes. */
function Card({ stack }: { stack: Stack }) {
  const read = useStack(stack.id);
  return <>{read.isSuccess && <p>card read</p>}<Start stack={stack} /></>;
}

async function openCard() {
  const f = updateFixture();
  const demo = await createDemoAdapter().getStack("media");
  const stack = (update: UpdateInfo) => ({ ...demo, id: "direct~project", name: "project", driftUnavailable: undefined, services: [{ ...demo.services[0]!, name: "app", update }] });
  const read = { next: async () => stack(version("1.1.0")) };
  f.adapter.getStack = async () => read.next();
  await f.adapter.getCurrentUser();
  renderWithApp(<><Card stack={stack(version("1.1.0"))} /><StackUpdateDialogController /></>, f.adapter);
  await screen.findByText("card read");
  return { read, stack, updates: () => f.writes().filter((w) => w.path.endsWith("/update")) };
}

it("reads the stack again after the click although the open card just read it", async () => {
  const { read, stack, updates } = await openCard();
  read.next = async () => stack(version("1.2.0"));
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  const dialog = await screen.findByRole("dialog");
  await within(dialog).findByRole("list", { name: t.serviceResults });
  expect(updates()).toHaveLength(0);
});

it("opens the dialog when the read after the click fails, although the card's read is retained", async () => {
  const { read, updates } = await openCard();
  read.next = async () => { throw new Error("example read failure"); };
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await screen.findByRole("dialog");
  expect(updates()).toHaveLength(0);
});

it.each([false, true])("ignores the card's read that was still running at the click (earlier data: %s)", async (loaded) => {
  const f = updateFixture();
  const demo = await createDemoAdapter().getStack("media");
  const stack = (tag: string) => ({ ...demo, id: "direct~project", name: "project", driftUnavailable: undefined, services: [{ ...demo.services[0]!, name: "app", update: version(tag) }] });
  const running = deferred<ReturnType<typeof stack>>(), reads: (boolean | undefined)[] = [];
  let hold = !loaded;
  f.adapter.getStack = async (_, fresh) => { reads.push(fresh); return reads.includes(true) ? stack("1.2.0") : hold ? running.promise : stack("1.1.0"); };
  await f.adapter.getCurrentUser();
  function Refresh() { const read = useStack("direct~project"); return <>{read.isSuccess && <p>card read</p>}<button onClick={() => void read.refetch()}>refresh</button></>; }
  renderWithApp(<><Refresh /><Start stack={stack("1.1.0")} /><StackUpdateDialogController /></>, f.adapter);
  if (loaded) { await screen.findByText("card read"); hold = true; await userEvent.click(screen.getByRole("button", { name: "refresh" })); }
  await waitFor(() => expect(reads).toHaveLength(loaded ? 2 : 1));
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await waitFor(() => expect(f.calls.some((call) => call.path.endsWith("/baseline"))).toBe(true));
  // The older answer arrives last; it must neither start the update nor replace the newer one.
  await act(async () => { running.resolve(stack("1.1.0")); });
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 100)); });
  expect(f.writes().filter((w) => w.path.endsWith("/update"))).toHaveLength(0);
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByRole("list", { name: t.serviceResults }).textContent).toContain("1.2.0");
});

it.each([
  ["another command cancels the stack query", async (client: QueryClient) => { await client.cancelQueries({ queryKey: queryKeys.stack("direct~project") }); }],
  ["the stack query is refreshed from the older state", async (client: QueryClient) => { await client.refetchQueries({ queryKey: queryKeys.stack("direct~project") }); }],
])("waits for its own read when %s", async (_, disturb) => {
  const f = updateFixture();
  const demo = await createDemoAdapter().getStack("media");
  const stack = (tag: string) => ({ ...demo, id: "direct~project", name: "project", driftUnavailable: undefined, services: [{ ...demo.services[0]!, name: "app", update: version(tag) }] });
  const own = deferred<ReturnType<typeof stack>>();
  let asked = false, answered = false;
  f.adapter.getStack = async (_, fresh) => { if (!fresh) return stack(answered ? "1.2.0" : "1.1.0"); asked = true; return own.promise; };
  await f.adapter.getCurrentUser();
  function Disturb() { const client = useQueryClient(); return <button onClick={() => void disturb(client)}>disturb</button>; }
  renderWithApp(<><Disturb /><Card stack={stack("1.1.0")} /><StackUpdateDialogController /></>, f.adapter);
  await screen.findByText("card read");
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await waitFor(() => expect(asked).toBe(true));
  await userEvent.click(screen.getByRole("button", { name: "disturb" }));
  // Every other read of the start has answered by now.
  await waitFor(() => expect(f.calls.some((call) => call.path.endsWith("/baseline"))).toBe(true));
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 100)); });
  const updates = () => f.writes().filter((w) => w.path.endsWith("/update"));
  expect([updates().length, screen.queryByRole("dialog") === null]).toEqual([0, true]);
  await act(async () => { answered = true; own.resolve(stack("1.2.0")); });
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByRole("list", { name: t.serviceResults }).textContent).toContain("1.2.0");
  expect(updates()).toHaveLength(0);
});

it.each(["before", "after"])("does not start when the page reads a newer version %s the start's own answer", async (order) => {
  const f = updateFixture();
  const demo = await createDemoAdapter().getStack("media");
  const stack = (tag: string) => ({ ...demo, id: "direct~project", name: "project", driftUnavailable: undefined, services: [{ ...demo.services[0]!, name: "app", update: version(tag) }] });
  const own = deferred<ReturnType<typeof stack>>(), baseline = deferred<void>(), read = f.adapter.getUpdateBaseline!;
  let asked = false, page = "1.1.0";
  f.adapter.getStack = async (_, fresh) => { if (!fresh) return stack(page); asked = true; return own.promise; };
  f.adapter.getUpdateBaseline = async (id) => { await baseline.promise; return read(id); };
  await f.adapter.getCurrentUser();
  function Notice() { const client = useQueryClient(); return <button onClick={() => void client.invalidateQueries({ queryKey: queryKeys.stack("direct~project") })}>notice</button>; }
  function Shown() { return <p data-testid="shown">{useStack("direct~project").data?.services.map(({ update }) => update.state === "version" ? update.latest.tag : "").join()}</p>; }
  renderWithApp(<><Notice /><Shown /><Card stack={stack("1.1.0")} /><StackUpdateDialogController /></>, f.adapter);
  await screen.findByText("card read");
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  await waitFor(() => expect(asked).toBe(true));
  const notice = async () => { page = "1.2.0"; await userEvent.click(screen.getByRole("button", { name: "notice" })); await waitFor(() => expect(screen.getByTestId("shown").textContent).toBe("1.2.0")); };
  const answer = () => act(async () => { own.resolve(stack("1.1.0")); });
  if (order === "before") { await notice(); await answer(); } else { await answer(); await notice(); }
  await act(async () => { baseline.resolve(); });
  await screen.findByRole("dialog");
  expect(f.writes().filter((w) => w.path.endsWith("/update"))).toHaveLength(0);
  // The older answer does not stay on the page either.
  await waitFor(() => expect(screen.getByTestId("shown").textContent).toBe("1.2.0"));
});

it("says in the dialog that the shown result comes from a retained host answer", async () => {
  const { updates } = await setup([pending], [{ ...pending, stale: true }]);
  await userEvent.click(screen.getByRole("button", { name: "start project" }));
  expect(within(await screen.findByRole("dialog")).queryByText(t.checkStale) !== null).toBe(true);
  expect(updates()).toHaveLength(0);
});
