// Source: docklet-next/docs/design/hub-backup.md
// Revision: 8f8c8f89bc6ebb7261862d0c35a6ddbc1513e9fa
// Retrieved: 2026-10-16
// License: Apache-2.0
// Deviations: Original HTTP mapping for the Hub backup UI in issue #32. M23 #391: shared problem-code decoding.

import type { components, operations } from "@/api/generated/schema";
import type { HubBackupApi, HubBackupAccess, HubBackupCopies, HubBackupOperation, HubBackupPolicy, HubBackupRun } from "@/domain/hub-backup";

import { AdapterOutcomeError } from "../capability";
import type { CsrfClient } from "./csrf-client";
import { problemCode } from "./problem-code";

type User = components["schemas"]["UserUser"];
type Activity = operations["get-activity"]["responses"][200]["content"]["application/json"];

function responseCode(body: unknown): string {
  if (!body || typeof body !== "object") return "http.error";
  // The shared decoder reads code, enveloped data.code and a coded problem detail; a coded title stays a fallback.
  const shared = problemCode(body);
  if (shared && /^[a-z][a-z0-9_.-]+$/.test(shared)) return shared;
  const title = (body as { title?: unknown }).title;
  return typeof title === "string" && /^[a-z][a-z0-9_.-]+$/.test(title) ? title : "http.error";
}

function error(body: unknown, status: number): AdapterOutcomeError {
  const bodyCode = responseCode(body);
  const code = bodyCode !== "http.error" ? bodyCode : status === 413 ? "backup.size_limit" : status === 415 ? "backup.unsupported_media_type" : bodyCode;
  return new AdapterOutcomeError({ kind: "error", code, status });
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function createHttpHubBackups(baseUrl: string, client: CsrfClient, uploadFactory: () => XMLHttpRequest = () => new XMLHttpRequest(), admit: () => Promise<void> = async () => {}): HubBackupApi {
  async function request(route: string, init?: RequestInit): Promise<unknown> {
    let response: Response;
    try {
      response = await client.fetch(`${baseUrl}${route}`, {
        ...init, headers: { Accept: "application/json", ...init?.headers },
      });
    } catch (cause) {
      if (cause instanceof AdapterOutcomeError) throw cause;
      throw error(null, 0);
    }
    let body: unknown;
    try { body = await response.json(); } catch { throw error(null, response.status); }
    if (!response.ok) throw error(body, response.status);
    return body;
  }

  function data(body: unknown): unknown {
    if (!isRecord(body) || body.success !== true || !("data" in body)) throw error({ code: "backup.invalid_response" }, 200);
    return body.data;
  }

  async function list(): Promise<HubBackupRun[]> {
    const result: HubBackupRun[] = [];
    let start = 0;
    for (;;) {
      const body = await request(`/backups?start=${start}&limit=100&sort=createdAt&order=desc`);
      const batch = data(body);
      if (!Array.isArray(batch) || !isRecord(body) || !isRecord(body.pagination) || typeof body.pagination.totalItems !== "number") {
        throw error({ code: "backup.invalid_response" }, 200);
      }
      result.push(...batch as HubBackupRun[]);
      start += batch.length;
      if (start >= body.pagination.totalItems) return result;
      if (batch.length === 0) throw error({ code: "backup.invalid_response" }, 200);
    }
  }

  return {
    async getHubBackupAccess(): Promise<HubBackupAccess> {
      let body: unknown;
      try { body = await request("/auth/me"); }
      catch (cause) {
        if (cause instanceof AdapterOutcomeError && cause.outcome.kind === "error" && (cause.outcome.status === 401 || cause.outcome.status === 403)) return { read: false, manage: false, restore: false };
        throw cause;
      }
      const user = data(body) as User;
      if (!isRecord(user) || typeof user.isGlobalAdmin !== "boolean") throw error({ code: "backup.invalid_response" }, 200);
      const global = user.permissionsByEnv?.global ?? [];
      const permitted = (name: string) => user.isGlobalAdmin && Array.isArray(global) && (global.includes(name) || global.includes("*"));
      return { read: permitted("system-backups:read"), manage: permitted("system-backups:manage"), restore: permitted("system-backups:restore") };
    },
    listHubBackups: list,
    async getHubBackupPolicies() {
      const body = await request("/backups/policies");
      if (!isRecord(body) || !Array.isArray(body.policies)) throw error({ code: "backup.invalid_response" }, 200);
      return body.policies as HubBackupPolicy[];
    },
    // Every save carries the copy target; an omitted target clears it (backend contract).
    async saveHubBackupPolicies(policies) {
      const body = await request("/backups/policies", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ policies: policies.map(({ id, enabled, retentionCount, schedule, targetId }) => ({ ...(id ? { id } : {}), enabled, retentionCount, schedule, ...(targetId ? { targetId } : {}) })) }) });
      if (!isRecord(body) || !Array.isArray(body.policies)) throw error({ code: "backup.invalid_response" }, 200);
      return body.policies as HubBackupPolicy[];
    },
    async getHubBackupCopies() {
      const body = await request("/backups/policies");
      if (!isRecord(body) || !isRecord(body.copyKey) || !Array.isArray(body.plainCopies)) throw error({ code: "backup.invalid_response" }, 200);
      return { key: body.copyKey, plain: body.plainCopies } as unknown as HubBackupCopies;
    },
    async getHubCopyKey() {
      const body = await request("/backups/copy-key", { cache: "no-store" });
      if (!isRecord(body) || typeof body.recoveryKey !== "string") throw error({ code: "backup.invalid_response" }, 200);
      return body.recoveryKey;
    },
    async deletePlainHubCopy(targetId, backupId) {
      await request(`/backups/plain-copies/${encodeURIComponent(targetId)}/${encodeURIComponent(backupId)}`, { method: "DELETE" });
    },
    async getHubBackupStorage() {
      const body = await request("/backups/storage");
      if (!isRecord(body) || typeof body.available !== "boolean") throw error({ code: "backup.invalid_response" }, 200);
      return body as components["schemas"]["BackupSystemBackupStorage"];
    },
    async getHubBackupMaintenance() {
      let body: unknown;
      try { body = await request("/backups/maintenance"); }
      catch (cause) {
        // A restore revokes the requesting session; normal admission then resumes.
        if (cause instanceof AdapterOutcomeError && cause.outcome.kind === "error" && (cause.outcome.status === 401 || cause.outcome.status === 403)) return { active: false };
        throw cause;
      }
      if (!isRecord(body) || typeof body.active !== "boolean") throw error({ code: "backup.invalid_response" }, 200);
      return body as components["schemas"]["BackupSystemBackupMaintenance"];
    },
    async getHubBackupActivityStatus(activityId) {
      const body = data(await request(`/environments/0/activities/${encodeURIComponent(activityId)}`)) as Activity["data"];
      if (!body?.activity || typeof body.activity.status !== "string") throw error({ code: "backup.invalid_response" }, 200);
      return body.activity.status;
    },
    async createHubBackup(policyId) {
      const body = await request("/backups", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(policyId ? { policyId } : {}) });
      if (!isRecord(body) || typeof body.id !== "string") throw error({ code: "backup.invalid_response" }, 200);
      return body as HubBackupRun;
    },
    async uploadHubBackup(file, onProgress, key) {
      let csrfToken: string;
      try { csrfToken = await client.token(); }
      catch (cause) {
        if (cause instanceof AdapterOutcomeError) throw cause;
        throw error(null, 0);
      }
      return new Promise<HubBackupOperation>((resolve, reject) => {
        const xhr = uploadFactory();
        xhr.open("POST", `${baseUrl}/backups/upload`);
        xhr.withCredentials = true;
        xhr.setRequestHeader("Content-Type", "application/octet-stream");
        xhr.setRequestHeader("Accept", "application/json");
        xhr.setRequestHeader("X-CSRF-Token", csrfToken);
        // A header, never the URL: URLs reach access logs.
        if (key) xhr.setRequestHeader("X-Docklet-Archive-Key", key);
        xhr.upload.onprogress = (event) => { if (event.lengthComputable) onProgress(Math.round(event.loaded / event.total * 100)); };
        xhr.onerror = () => reject(error(null, 0));
        xhr.onload = () => {
          let body: unknown;
          try { body = JSON.parse(xhr.responseText); } catch { reject(error(null, xhr.status)); return; }
          if (xhr.status < 200 || xhr.status >= 300) { reject(error(body, xhr.status)); return; }
          if (!isRecord(body) || typeof body.backupId !== "string") { reject(error({ code: "backup.invalid_response" }, xhr.status)); return; }
          onProgress(100);
          resolve(body as HubBackupOperation);
        };
        xhr.send(file);
      });
    },
    async restoreHubBackup(id) {
      const body = await request(`/backups/${encodeURIComponent(id)}/restore`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ confirmBackupId: id }) });
      if (!isRecord(body) || typeof body.activityId !== "string") throw error({ code: "backup.invalid_response" }, 200);
      return body as HubBackupOperation;
    },
    async deleteHubBackup(id) {
      const body = await request(`/backups/${encodeURIComponent(id)}`, { method: "DELETE" });
      if (!isRecord(body) || typeof body.activityId !== "string") throw error({ code: "backup.invalid_response" }, 200);
      return body as HubBackupOperation;
    },
    async downloadHubBackup(id) {
      // The browser navigation bypasses fetch, so it takes the session's logout admission itself.
      await admit();
      const link = document.createElement("a");
      link.href = `${baseUrl}/backups/${encodeURIComponent(id)}/download`;
      link.download = "";
      document.body.append(link);
      link.click();
      link.remove();
    },
  };
}
