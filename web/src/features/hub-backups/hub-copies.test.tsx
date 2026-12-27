// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for encrypted Hub archive copies: key, upload with a key and unencrypted leftovers.

import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setAppLocale } from "@/app/i18n/locale-store";
import { AdapterOutcomeError } from "@/data/capability";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { createHttpHubBackups } from "@/data/http/hub-backups";
import type { HubBackupCopies, HubBackupPolicy } from "@/domain/hub-backup";
import { deSettings } from "@/features/settings/messages/de";
import { renderRoutes } from "@/test/render";

import HubBackupsPage from "./HubBackupsPage";
import { deHubBackups } from "./messages/de";

const text = deHubBackups.copies;
const policy: HubBackupPolicy = { id: "hub-daily", enabled: true, schedule: "0 0 3 * * *", retentionCount: 7, targetId: "nas" };
const failure = (code: string, status = 422) => new AdapterOutcomeError({ kind: "error", code, status });

function page(copies?: HubBackupCopies) {
  const adapter = createDemoAdapter({ hubBackupScenario: "list" });
  if (copies) adapter.getHubBackupCopies = vi.fn(async () => copies);
  renderRoutes([{ path: "/hub-backups", element: <HubBackupsPage /> }], ["/hub-backups"], adapter);
  return adapter;
}
afterEach(() => { vi.restoreAllMocks(); setAppLocale("de"); });

describe("encrypted Hub archive copies", () => {
  it("shows nothing about a key while no schedule copies", async () => {
    page();
    await screen.findByText("system-demo-1");
    expect(screen.queryByText(text.keyTitle)).toBe(null);
  });

  it("opens the key dialog after the first target is saved and remembers that the key was seen", async () => {
    const adapter = page();
    await adapter.saveHubBackupPolicies([policy]);
    const show = vi.spyOn(adapter, "getHubCopyKey");
    await userEvent.click(await screen.findByRole("button", { name: deHubBackups.save }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).queryByText(text.keyWarning) !== null).toBe(true);
    expect(show).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: deSettings.backups.confirmKey }));
    const key = await adapter.getHubCopyKey();
    expect((await within(dialog).findByText(key)) !== null).toBe(true);
    await userEvent.click(within(dialog).getAllByRole("button", { name: deSettings.backups.close })[0]!);
    expect((await screen.findByText(text.keySaved)) !== null).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: deHubBackups.save }));
    await waitFor(() => expect(screen.getByRole("button", { name: deHubBackups.save }).hasAttribute("disabled")).toBe(false));
    expect(screen.queryByRole("dialog")).toBe(null);
  });

  it("keeps asking until somebody has opened the key", async () => {
    page({ key: { configured: true, viewed: false }, plain: [] });
    expect((await screen.findByText(text.keyUnsaved)) !== null).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: text.showKey }));
    expect((await screen.findByRole("dialog")) !== null).toBe(true);
  });

  it("lists unencrypted archives and deletes one only after confirmation", async () => {
    const adapter = page({ key: { configured: true, viewed: true }, plain: [{ targetId: "nas", backupId: "system-old", size: 2048, modifiedAt: "2026-12-01T03:00:00Z" }] });
    const remove = vi.spyOn(adapter, "deletePlainHubCopy").mockRejectedValueOnce(failure("backup.copy.mount-failed", 502)).mockResolvedValue(undefined);
    await userEvent.click(await screen.findByRole("button", { name: text.plainDeleteLabel.replace("{name}", "system-old") }));
    const dialog = await screen.findByRole("dialog");
    expect(remove).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: text.plainDelete }));
    expect((await within(dialog).findByText(deHubBackups.errors.target)) !== null).toBe(true);
    await userEvent.click(within(dialog).getByRole("button", { name: text.plainDelete }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBe(null));
    expect(remove).toHaveBeenLastCalledWith("nas", "system-old");
  });

  it("asks for the key of a foreign archive and keeps the file for the next try", async () => {
    const adapter = page();
    const upload = vi.spyOn(adapter, "uploadHubBackup").mockRejectedValueOnce(failure("backup.archive_key_required")).mockRejectedValueOnce(failure("backup.archive_key_invalid"));
    await screen.findByText("system-demo-1");
    await userEvent.click(screen.getByRole("button", { name: deHubBackups.upload }));
    expect(screen.queryByLabelText(deHubBackups.archiveKey)).toBe(null);
    const file = new File(["age"], "system-1.tar.age");
    fireEvent.change(screen.getByLabelText(deHubBackups.chooseFile), { target: { files: [file] } });
    const send = () => screen.getByRole("button", { name: deHubBackups.uploadAction });
    await userEvent.click(send());
    expect((await screen.findByText(deHubBackups.errors.keyRequired)) !== null).toBe(true);
    expect(upload).toHaveBeenLastCalledWith(file, expect.anything(), undefined);
    expect(send().hasAttribute("disabled")).toBe(true);
    await userEvent.type(screen.getByLabelText(deHubBackups.archiveKey), " WRONG ");
    await userEvent.click(send());
    expect((await screen.findByText(deHubBackups.errors.keyInvalid)) !== null).toBe(true);
    expect(upload).toHaveBeenLastCalledWith(file, expect.anything(), "WRONG");
    await userEvent.click(send());
    await waitFor(() => expect(screen.queryByRole("dialog")).toBe(null));
  });
});

describe("HTTP contract of the copies", () => {
  const client = (body: unknown, status = 200) => {
    const fetch = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));
    return { fetch, token: async () => "csrf" };
  };

  it("reads key state and leftovers from the policies and refuses an answer without them", async () => {
    const copies = { copyKey: { configured: true, viewed: false }, plainCopies: [{ targetId: "nas", backupId: "a", size: 1, modifiedAt: "2026-12-01T03:00:00Z" }] };
    expect(await createHttpHubBackups("/api", client({ policies: [], ...copies })).getHubBackupCopies()).toEqual({ key: copies.copyKey, plain: copies.plainCopies });
    await expect(createHttpHubBackups("/api", client({ policies: [] })).getHubBackupCopies()).rejects.toMatchObject({ outcome: { code: "backup.invalid_response" } });
  });

  it("reads the key uncached and deletes a leftover by target and archive", async () => {
    const read = client({ recoveryKey: "KEY" });
    expect(await createHttpHubBackups("/api", read).getHubCopyKey()).toBe("KEY");
    expect(read.fetch.mock.calls[0]![0]).toBe("/api/backups/copy-key");
    expect(read.fetch.mock.calls[0]![1]?.cache).toBe("no-store");
    const remove = client({ policies: [] });
    await createHttpHubBackups("/api", remove).deletePlainHubCopy("nas/1", "system-1");
    expect(remove.fetch.mock.calls[0]![0]).toBe("/api/backups/plain-copies/nas%2F1/system-1");
    expect(remove.fetch.mock.calls[0]![1]?.method).toBe("DELETE");
  });

  it("sends the archive key as a header and never in the address", async () => {
    for (const key of [undefined, "SECRET"]) {
      const headers = new Map<string, string>();
      let address = "";
      const xhr = { upload: {}, open: (_method: string, url: string) => { address = url; }, setRequestHeader: (name: string, value: string) => headers.set(name, value), status: 202, responseText: JSON.stringify({ backupId: "a", activityId: "b", status: "success" }), send() { (this as unknown as { onload: () => void }).onload(); } };
      await createHttpHubBackups("/api", client({}), () => xhr as unknown as XMLHttpRequest).uploadHubBackup(new File(["x"], "a.tar.age"), () => undefined, key);
      expect(headers.get("X-Docklet-Archive-Key")).toBe(key);
      expect(address).toBe("/api/backups/upload");
    }
  });
});
