// Source: docklet-next/docs/design/local-image-rebuild-hints.md
// Revision: eb71e97b06087e5fc80b4fe82b820e87c0810631
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original HTTP-to-UI regressions for local image rebuild advice; #747 image badge without pointer.

import { act, screen, waitFor, within } from "@testing-library/react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import { queryKeys } from "@/data/query-keys";
import { setAppLocale } from "@/app/i18n/locale-store";
import { ContainerInspector } from "@/features/containers/ContainerInspector";
import ContainerPage from "@/features/containers/ContainerPage";
import { ContainerUpdates } from "@/features/containers/ContainerUpdates";
import { updatesSummary } from "@/features/dashboard/attention";
import { ImageDetails } from "@/features/images/ImageDetails";
import { ImageUpdate } from "@/features/images/ImageUpdate";
import { summarizeUpdates } from "@/domain/updates";
import { StackUpdateIndicator, UpdateIndicator } from "@/shared/components/updates/update-indicator";
import { StackUpdatePanel, UpdateChip, UpdatePanel } from "@/shared/components/updates/update-panel";
import { renderRoutes, renderWithApp } from "@/test/render";
import { deferred } from "./activity-reader.test-support";
import { observation } from "./update-observation.test-support";
import { advice, build, imageId, local, rebuildFixture } from "./rebuild-advice.test-support";

afterEach(() => setAppLocale("de"));

it.each([
  ["en-US", "Rebuild recommended", "View image security", "Highest severity", "Critical", "Known exploited (KEV)", "Pull again"],
  ["de", "Neubau empfohlen", "Zur Image-Sicherheit", "Höchster Schweregrad", "Kritisch", "Bekannt ausgenutzt (KEV)", "Erneut ziehen"],
] as const)("projects inventory into advice chips and image details in %s", async (locale, title, security, severity, critical, kev, pull) => {
  setAppLocale(locale);
  const f = rebuildFixture();
  const [[container], [stack], [image], [host]] = await Promise.all([f.adapter.listContainers(), f.adapter.listStacks(), f.adapter.listImages(), f.adapter.listHosts()]);
  const view = renderWithApp(<>
    <div data-testid="container-chip"><UpdateIndicator name={container!.name} update={container!.update} /></div>
    <div data-testid="stack-chip"><StackUpdateIndicator name={stack!.name} services={stack!.services} /></div>
    <div data-testid="service-chip"><UpdateChip update={stack!.services[0]!.update} /></div>
    <div data-testid="image-chip"><ImageUpdate image={image!} /></div>
  </>, f.adapter);
  for (const id of ["container-chip", "stack-chip", "service-chip", "image-chip"]) {
    const chip = within(screen.getByTestId(id)).getByText(title);
    expect(chip.getAttribute("data-tone")).toBe("warn");
    expect(chip.querySelector("svg.lucide-hammer") !== null).toBe(true);
    // #747: nothing opens from the image row, so its badge shows no pointer.
    expect(chip.classList.contains("cursor-pointer")).toBe(id !== "image-chip");
    // Sandbox A5: the image row is clickable, so the badge sets its own default cursor.
    expect(chip.classList.contains("cursor-default")).toBe(id === "image-chip");
    if (id === "container-chip" || id === "stack-chip") expect(within(screen.getByTestId(id)).getByRole("button").getAttribute("aria-label")).toContain(title);
  }
  view.unmount();
  renderWithApp(<ImageDetails id={image!.id} image={image} host={host} onClose={vi.fn()} onPull={vi.fn()} onRemove={vi.fn()} />, f.adapter);
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByText(title) !== null).toBe(true);
  expect(within(dialog).getByText(severity) !== null).toBe(true);
  expect(within(dialog).getByText(critical, { exact: false }) !== null).toBe(true);
  expect(within(dialog).getByText(kev) !== null).toBe(true);
  expect(within(dialog).getByText("3") !== null).toBe(true);
  expect(Array.from(dialog.querySelectorAll("time"), (t) => t.dateTime)).toEqual(expect.arrayContaining([advice.scannedAt, advice.imageCreated]));
  expect((await within(dialog).findByRole("link", { name: security })).getAttribute("href")).toBe("/security?tab=images");
  await waitFor(() => expect(within(dialog).getByRole("button", { name: pull }).hasAttribute("disabled")).toBe(false));
  expect(within(dialog).queryByRole("link", { name: /open update|update öffnen/i }) === null).toBe(true);
  expect(dialog.querySelector("pre code") === null).toBe(true);
});

it("keeps local advice out of stack and dashboard counts", async () => {
  const f = rebuildFixture();
  const [containers, stacks] = await Promise.all([f.adapter.listContainers(), f.adapter.listStacks()]);
  const [stack] = stacks;
  expect({
    stackPending: summarizeUpdates(stack!.services).pending,
    dashboard: updatesSummary(stacks, containers),
  }).toEqual({ stackPending: 0, dashboard: { count: 0, href: "/stacks" } });
  const adviceUpdate = stack!.services[0]!.update;
  const current = adviceUpdate.current;
  const service = (update: typeof adviceUpdate) => ({ name: "other", update });
  expect(summarizeUpdates([service({ current, state: "local" }), ...stack!.services]).visual).toBe("local-advice");
  expect(summarizeUpdates([...stack!.services, service({ current, state: "rebuild", latest: current, checkedAt: advice.scannedAt, registry: "docker.io" })]).visual).toBe("rebuild");
  expect(summarizeUpdates([...stack!.services, service({ current, state: "error", message: "", checkedAt: advice.scannedAt })]).visual).toBe("error");
});

it("offers neither a stack nor a container update action for rebuild advice", async () => {
  const f = rebuildFixture();
  const [[stack], containers] = await Promise.all([f.adapter.listStacks(), f.adapter.listContainers()]);
  const standalone = containers.find((c) => c.origin === "standalone")!;
  const actions = { onUpdate: vi.fn(), onUpdateChecked: vi.fn() };
  renderWithApp(<>
    <StackUpdatePanel services={stack!.services} actions={actions} />
    <UpdatePanel update={standalone.update} actions={actions} />
    <ContainerUpdates c={standalone} select={vi.fn()} />
  </>, f.adapter);
  expect(screen.queryByRole("button", { name: "Stack aktualisieren" }) === null).toBe(true);
  expect(screen.queryByRole("button", { name: "Container aktualisieren" }) === null).toBe(true);
  expect(f.writes()).toHaveLength(0);
});

it("preserves local rows when their optional advice is malformed", async () => {
  const f = rebuildFixture();
  const invalid = { ...local, rebuildAdvice: { ...advice, findingCount: 0 } };
  f.inventory.containers[0] = { ...f.inventory.containers[0]!, updateInfo: invalid };
  f.inventory.images[0] = { ...f.inventory.images[0]!, updateInfo: invalid };
  const project = f.inventory.projects[0]!;
  f.inventory.projects[0] = { ...project, updateInfo: { ...project.updateInfo!, serviceUpdates: { "web.Api": { imageRef: local.imageRef, updateInfo: invalid } } } };
  const [[container], [image], [stack]] = await Promise.all([f.adapter.listContainers(), f.adapter.listImages(), f.adapter.listStacks()]);
  for (const update of [container?.update, image?.updateObservation, stack?.services[0]?.update]) {
    expect(update?.state).toBe("local");
  }
  expect([container?.update, image?.updateObservation, stack?.services[0]?.update].map((update) =>
    update && "rebuildAdvice" in update ? update.rebuildAdvice : undefined,
  )).toEqual([undefined, undefined, undefined]);
});

it("drops advice on a non-local state and Compose outside container details", async () => {
  const f = rebuildFixture();
  f.inventory.containers[0] = { ...f.inventory.containers[0]!, updateInfo: { ...observation("current"), rebuildAdvice: advice } };
  f.inventory.images[0] = { ...f.inventory.images[0]!, updateInfo: { ...local, rebuildAdvice: { ...advice, compose: build } } };
  const [[container], [image]] = await Promise.all([f.adapter.listContainers(), f.adapter.listImages()]);
  expect(container?.update.state).toBe("current");
  expect(container?.update && "rebuildAdvice" in container.update).toBe(false);
  expect(image?.updateObservation?.rebuildAdvice?.compose).toBeUndefined();
});

it("drops image-row advice that names another image ID", async () => {
  const f = rebuildFixture();
  const other = `sha256:${"f".repeat(64)}`;
  f.inventory.images[0] = { ...f.inventory.images[0]!, updateInfo: { ...local, rebuildAdvice: { ...advice, imageId: other } } };
  const [image] = await f.adapter.listImages();
  expect(image?.updateObservation?.state).toBe("local");
  expect(image?.updateObservation?.rebuildAdvice).toBeUndefined();
});

it("uses the actual container detail route for commands on the page", async () => {
  setAppLocale("en-US");
  const f = rebuildFixture();
  renderRoutes([{ path: "/containers/:containerId", element: <ContainerPage /> }], ["/containers/direct~web"], f.adapter);
  await screen.findByText("Run these commands on the host of the stack.");
  expect(screen.getByText("Rebuild recommended") !== null).toBe(true);
  expect(document.querySelector("pre code")?.textContent?.split("\n")).toEqual([
    "docker compose --project-directory '/srv/projects/example app' -p example build --pull --no-cache -- web.Api",
    "docker compose --project-directory '/srv/projects/example app' -p example up -d --no-deps -- web.Api",
  ]);
  expect(f.calls.some((c) => c.path === "/api/environments/direct/containers/web")).toBe(true);
});

it.each(["list", "detail"] as const)("keeps dated evidence but hides an inspector command when %s is replayed", async (source) => {
  const f = rebuildFixture();
  f.inventory.staleInventory = source === "list";
  f.inventory.staleDetail = source === "detail";
  f.state.denied.add("getSecurity");
  // Only the detail has the creation timestamp, so its appearance proves that the GET was consumed.
  const { imageCreated: stamp, ...summaryAdvice } = advice;
  f.inventory.containers[0] = { ...f.inventory.containers[0]!, updateInfo: { ...local, rebuildAdvice: summaryAdvice } };
  const [[container], [host]] = await Promise.all([f.adapter.listContainers(), f.adapter.listHosts()]);
  renderWithApp(<ContainerInspector container={container} host={host} onClose={vi.fn()} />, f.adapter);
  const dialog = await screen.findByRole("dialog");
  await waitFor(() => expect(dialog.querySelector(`time[datetime="${stamp}"]`) !== null).toBe(true));
  expect(dialog.querySelector(`time[datetime="${advice.scannedAt}"]`) !== null).toBe(true);
  expect(within(dialog).getByText("Neubau empfohlen") !== null).toBe(true);
  expect(dialog.querySelector("pre code") === null).toBe(true);
  expect(within(dialog).queryByRole("link", { name: "Zur Image-Sicherheit" }) === null).toBe(true);
});

it.each([
  [undefined, "Rebuild the image with a fresh base image."],
  ["image", "This service uses a prebuilt image; rebuild or reload it from its source."],
  ["external", "This container belongs to Compose project example, service web.Api. Rebuild it with a fresh base image from the files it was created with."],
] as const)("shows guidance without commands for %s", async (source, expected) => {
  setAppLocale("en-US");
  const f = rebuildFixture();
  f.inventory.detail.updateInfo = { ...local, rebuildAdvice: { ...advice, ...(source ? { compose: { source, project: build.project, service: build.service } } : {}) } };
  const [[container], [host]] = await Promise.all([f.adapter.listContainers(), f.adapter.listHosts()]);
  renderWithApp(<ContainerInspector container={container} host={host} onClose={vi.fn()} />, f.adapter);
  const dialog = await screen.findByRole("dialog");
  expect(await within(dialog).findByText(expected).then(Boolean)).toBe(true);
  expect(dialog.querySelector("pre code") === null).toBe(true);
});

it("does not use Compose data for a different image identity", async () => {
  const f = rebuildFixture();
  const differentImage = `sha256:${"b".repeat(64)}`;
  f.inventory.detail.imageId = differentImage;
  f.inventory.detail.updateInfo = { ...local, rebuildAdvice: { ...advice, imageId: differentImage, findingCount: 99, compose: build } };
  const [[container], [host]] = await Promise.all([f.adapter.listContainers(), f.adapter.listHosts()]);
  expect(container?.imageId).toBe(`direct~${imageId}`);
  let client!: QueryClient;
  function Inspector() {
    client = useQueryClient();
    return <ContainerInspector container={container} host={host} onClose={vi.fn()} />;
  }
  renderWithApp(<Inspector />, f.adapter);
  const dialog = await screen.findByRole("dialog");
  await waitFor(() => expect(client.getQueryState(queryKeys.containerHealth(container!.id))?.status).toBe("success"));
  expect(within(dialog).getByText("3") !== null).toBe(true);
  expect(within(dialog).queryByText("99") === null).toBe(true);
  expect(dialog.querySelector("pre code") === null).toBe(true);
});

it("keeps the dated advice after a failed detail refresh and withdraws its commands", async () => {
  const f = rebuildFixture();
  const [[container], [host]] = await Promise.all([f.adapter.listContainers(), f.adapter.listHosts()]);
  let client!: QueryClient;
  function Inspector() {
    client = useQueryClient();
    return <ContainerInspector container={container} host={host} onClose={vi.fn()} />;
  }
  renderWithApp(<Inspector />, f.adapter);
  const dialog = await screen.findByRole("dialog");
  await within(dialog).findByText("Diese Befehle auf dem Host des Stacks ausführen.");
  f.inventory.detailFails = true;
  await act(async () => { await client.refetchQueries({ queryKey: queryKeys.containerHealth(container!.id) }); });
  expect(client.getQueryState(queryKeys.containerHealth(container!.id))?.status).toBe("error");
  expect(dialog.querySelector(`time[datetime="${advice.scannedAt}"]`) !== null).toBe(true);
  await waitFor(() => expect(dialog.querySelector("pre code") === null).toBe(true));
});

it("does not grant a denied pull or security link to an advised image", async () => {
  const f = rebuildFixture();
  f.state.denied.add("pullImage");
  f.state.denied.add("getSecurity");
  const [[image], [host]] = await Promise.all([f.adapter.listImages(), f.adapter.listHosts()]);
  let client!: QueryClient;
  function Details() {
    client = useQueryClient();
    return <ImageDetails id={image!.id} image={image} host={host} onClose={vi.fn()} onPull={vi.fn()} onRemove={vi.fn()} />;
  }
  renderWithApp(<Details />, f.adapter);
  const dialog = await screen.findByRole("dialog");
  await waitFor(() => expect(client.getQueryState(["capability", "getSecurity", "hub", "0"])?.status).toBe("success"));
  await waitFor(() => expect(client.getQueryState(["capability", "pullImage", "host", "direct"])?.status).toBe("success"));
  expect(within(dialog).getByText("Neubau empfohlen") !== null).toBe(true);
  expect(within(dialog).getByRole("button", { name: "Erneut ziehen" }).hasAttribute("disabled")).toBe(true);
  expect(within(dialog).queryAllByRole("link").some((link) => link.getAttribute("href")?.startsWith("/security"))).toBe(false);
});

// #747: the list advice carries no Compose mapping, so the page shows no
// guidance sentence until the container details have answered.
it("shows no generic guidance on the container page while the details are pending", async () => {
  setAppLocale("en-US");
  const f = rebuildFixture();
  const held = deferred<void>();
  const hold = f.state.hold;
  f.state.hold = (path, init) => path.endsWith("/containers/web") ? held.promise.then(() => hold!(path, init)!) : hold!(path, init);
  renderRoutes([{ path: "/containers/:containerId", element: <ContainerPage /> }], ["/containers/direct~web"], f.adapter);
  await screen.findByText("Rebuild recommended");
  await waitFor(() => expect(f.calls.some((c) => c.path === "/api/environments/direct/containers/web")).toBe(true));
  expect(screen.queryByText("Rebuild the image with a fresh base image.") === null).toBe(true);
  held.resolve();
  await screen.findByText("Run these commands on the host of the stack.");
  expect(screen.queryByText("Rebuild the image with a fresh base image.") === null).toBe(true);
});
