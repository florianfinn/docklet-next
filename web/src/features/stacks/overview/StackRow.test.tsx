import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { HOSTS } from "@/data/demo/fixtures/hosts";
import { STACKS } from "@/data/demo/fixtures/stacks";
import { renderWithApp } from "@/test/render";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { Table, TableBody } from "@/shared/ui/table";

import { StackRow } from "./StackRow";

const stack = STACKS.find((s) => s.id === "media");
const host = HOSTS.find((h) => h.id === "atlas");
const columns = ["name", "status", "host", "services", "updates", "load"].map((id) => ({ id, label: id }));

function setup(onSelect = vi.fn(), adapter = createDemoAdapter()) {
  if (!stack) throw new Error("fixture missing");
  const view = renderWithApp(
    <Table>
      <TableBody>
        <StackRow stack={stack} host={host} mode="compact" view="table" columns={columns} selecting selected={false} onSelect={onSelect} memLimitMb={2048} />
      </TableBody>
    </Table>,
    adapter,
  );
  const row = screen.getByRole("row");
  return { ...view, row, onSelect };
}

describe("stack row navigation", () => {
  it("navigates when the row background is clicked", async () => {
    const { row, router } = setup();
    const cells = within(row).getAllByRole("cell");
    await userEvent.click(cells[2] as HTMLElement);
    expect(router.state.location.pathname).toBe("/stacks/media");
  });

  it("offers a real link for keyboard and assistive technology", () => {
    const { row } = setup();
    const link = within(row).getByRole("link", { name: /Media/ });
    expect(link.getAttribute("href") === "/stacks/media").toBe(true);
  });

  it("does not navigate when the selection checkbox is used", async () => {
    const { row, router, onSelect } = setup();
    await userEvent.click(within(row).getByRole("checkbox"));
    expect(onSelect).toHaveBeenCalledWith("media", true);
    expect(router.state.location.pathname).toBe("/");
  });

  it("opens the update hover card instead of navigating, also by keyboard", async () => {
    const { row, router } = setup();
    const trigger = within(row).getByRole("button", { name: /Update-Status für Media/ });
    await userEvent.click(trigger);
    expect(router.state.location.pathname).toBe("/");
    const dialog = await screen.findByRole("dialog");
    // Clicking inside portalled content bubbles through React but must not navigate.
    await userEvent.click(within(dialog).getByText(/Updates verfügbar/));
    expect(router.state.location.pathname).toBe("/");
    expect(within(dialog).getByRole("button", { name: "Stack aktualisieren" }) instanceof HTMLButtonElement).toBe(true);
  });

  it("live, names the hover card action after the dialog it opens", async () => {
    const { row } = setup(vi.fn(), { ...createDemoAdapter(), kind: "http" });
    await userEvent.click(within(row).getByRole("button", { name: /Update-Status für Media/ }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).queryByRole("button", { name: "Updates ansehen" }) !== null).toBe(true);
    expect(within(dialog).queryByRole("button", { name: "Stack aktualisieren" }) === null).toBe(true);
  });

  it("opens the actions menu without navigating", async () => {
    const { row, router } = setup();
    await userEvent.click(within(row).getByRole("button", { name: /Weitere Aktionen: Media/ }));
    expect(router.state.location.pathname).toBe("/");
    expect((await screen.findByRole("menu")) instanceof HTMLElement).toBe(true);
  });
});

describe("stack card", () => {
  it("shows every column as a labelled field, keeps selection and navigates from the card", async () => {
    if (!stack) throw new Error("fixture missing");
    const onSelect = vi.fn();
    const advanced = [...columns, { id: "ports", label: "Ports" }, { id: "deploy", label: "Letzter Deploy" }];
    const { router } = renderWithApp(
      <ul>
        <StackRow stack={stack} host={host} mode="advanced" view="cards" columns={advanced} selecting selected={false} onSelect={onSelect} memLimitMb={2048} />
      </ul>,
    );
    const card = screen.getByRole("listitem");
    // Every non-name column becomes a term; nothing of Advanced is dropped.
    expect(within(card).getAllByRole("term").map((el) => el.textContent)).toEqual(["status", "host", "services", "updates", "load", "Ports", "Letzter Deploy"]);
    await userEvent.click(within(card).getByRole("checkbox", { name: "Media auswählen" }));
    expect(onSelect).toHaveBeenCalledWith("media", true);
    expect(router.state.location.pathname).toBe("/");
    await userEvent.click(within(card).getByText("Ports"));
    expect(router.state.location.pathname).toBe("/stacks/media");
  });
});

describe("stack auto-update badge", () => {
  const render = (autoUpdate?: Parameters<typeof StackRow>[0]["autoUpdate"]) =>
    renderWithApp(
      <Table>
        <TableBody>
          <StackRow stack={stack!} host={host} mode="advanced" view="table" columns={columns} selecting={false} selected={false} onSelect={vi.fn()} memLimitMb={0} autoUpdate={autoUpdate} />
        </TableBody>
      </Table>,
    );

  it("shows a scheduled auto-update as a compact badge with its window", () => {
    render({ mode: "weekly", day: "sun", time: "04:00" });
    const badge = screen.getByLabelText(/^Automatisch · /);
    expect([badge.textContent, badge.getAttribute("title") === badge.getAttribute("aria-label")]).toEqual(["Auto", true]);
  });

  it("shows nothing for a stack that only checks", () => {
    render();
    expect(screen.queryByLabelText(/^Automatisch · /) === null).toBe(true);
  });
});

describe("stack ports and unchecked updates", () => {
  const updateColumns = [...columns, { id: "ports", label: "Ports" }];
  function renderStopped(view: "table" | "cards", count: number) {
    const stopped = {
      ...stack!,
      services: [{ ...stack!.services[0]!, state: "stopped" as const, condition: undefined,
        update: { state: "unchecked" as const, current: stack!.services[0]!.image },
        ports: Array.from({ length: count }, (_, i) => ({ container: String(8000 + i) })),
      }],
    };
    const entry = <StackRow stack={stopped} host={host} mode="advanced" view={view} columns={updateColumns} selecting={false} selected={false} onSelect={vi.fn()} memLimitMb={0} />;
    return renderWithApp(view === "cards" ? <ul>{entry}</ul> : <Table><TableBody>{entry}</TableBody></Table>);
  }

  it.each(["table", "cards"] as const)("lists two of four ports with the full list reachable in a %s", async (view) => {
    const { container, router } = renderStopped(view, 4);
    expect([...container.querySelectorAll("[data-slot=truncated-item]")].map((item) => item.textContent)).toEqual(["8000", "8001"]);
    const trigger = container.querySelector<HTMLButtonElement>("[data-slot=truncated-more]")!;
    expect(trigger.textContent).toBe("+2");
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    expect(within(screen.getByRole("dialog")).getAllByRole("listitem").map((item) => item.textContent)).toEqual(["8000", "8001", "8002", "8003"]);
    expect(router.state.location.pathname).toBe("/");
  });

  it("shows all three ports and keeps the stopped stack's check details on its dash", async () => {
    const { container, router } = renderStopped("table", 3);
    expect([...container.querySelectorAll("[data-slot=truncated-item]")].map((item) => item.textContent)).toEqual(["8000", "8001", "8002"]);
    const trigger = screen.getByRole("button", { name: /Update-Status für Media/ });
    expect(trigger.textContent).toBe("–");
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    expect((await screen.findByRole("dialog")).textContent).toContain("Noch nicht geprüft");
    expect(router.state.location.pathname).toBe("/");
  });
});
