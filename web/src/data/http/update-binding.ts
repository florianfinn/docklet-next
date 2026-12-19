// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original typed binding and read-only eligibility decoders; #735 outside-project path; M60 variable binding metadata. M60 #841: optional effective strategy and source decoding. M64 #853: optional saved revision.

import type { components } from "@/api/generated/schema";
import { IMAGE_BINDING_KEYS } from "../wire-catalogue-update";
import { bool, choice, id, invalidUpdate, record } from "./update-validation";
export type ImageBinding = components["schemas"]["ImageBinding"];
import type { UpdateEligibility } from "@/domain/stack-updates";
export type { UpdateEligibility } from "@/domain/stack-updates";
export function imageBinding(value: unknown): ImageBinding {
  const o = record(value), scope = choice(o.scope, ["project", "service"]), reason = choice(o.reason, Object.keys(IMAGE_BINDING_KEYS) as ImageBinding["reason"][]);
  if (scope === "project" && o.service !== undefined || scope === "service" && (typeof o.service !== "string" || !o.service.trim() || o.service.length > 128)) throw invalidUpdate();
  const variableReason = reason.startsWith("variable-");
  const variable = o.variable === undefined ? undefined : id(o.variable);
  if (variable !== undefined && (!variableReason || !/^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(variable))) throw invalidUpdate();
  const path = o.path === undefined ? undefined : id(o.path);
  // outside-project names the input as written; variable-reference names the stack-relative interpolation file.
  if (path !== undefined && (path.length > 512 || reason !== "outside-project" && (reason !== "variable-reference" || path.startsWith("/") || path.split("/").includes("..")))) throw invalidUpdate();
  const shape = o.shape === undefined ? undefined : choice(o.shape, ["whole", "tag"]);
  if (shape !== undefined && !variableReason) throw invalidUpdate();
  const targetValue = o.targetValue === undefined ? undefined : id(o.targetValue);
  if (targetValue !== undefined && (reason !== "variable-reference" || targetValue.length > 512)) throw invalidUpdate();
  const sharedWith = o.sharedWith === undefined ? undefined : Array.isArray(o.sharedWith) && o.sharedWith.length <= 8 ? o.sharedWith.map((v) => { const name = id(v); if (name.length > 128) throw invalidUpdate(); return name; }) : (() => { throw invalidUpdate(); })();
  if (sharedWith !== undefined && !variableReason) throw invalidUpdate();
  return { scope, reason, ...(scope === "service" ? { service: id(o.service) } : {}), ...(variable === undefined ? {} : { variable }), ...(path === undefined ? {} : { path }), ...(shape === undefined ? {} : { shape }), ...(targetValue === undefined ? {} : { targetValue }), ...(sharedWith === undefined ? {} : { sharedWith }) };
}
export function updateEligibility(value: unknown): UpdateEligibility {
  const o = record(value);
  if (!Array.isArray(o.services) || o.services.length > 256) throw invalidUpdate();
  const names = new Set<string>();
  const services = o.services.map((v) => {
    const row = record(v), service = id(row.service), eligible = bool(row.eligible);
    if (service.length > 128 || names.has(service)) throw invalidUpdate(); names.add(service);
    const binding = row.binding === undefined ? undefined : imageBinding(row.binding);
    if (eligible && binding || !eligible && !binding || binding?.scope === "service" && binding.service !== service) throw invalidUpdate();
    const strategy = row.strategy === undefined ? undefined : choice(row.strategy, ["digest", "tag"]);
    const policySource = row.policySource === undefined ? undefined : choice(row.policySource, ["default", "label"]);
    return { service, eligible, ...(strategy ? { strategy } : {}), ...(policySource ? { policySource } : {}), ...(binding ? { binding } : {}) };
  });
  const project = o.project === undefined ? undefined : imageBinding(o.project);
  if (project && project.scope !== "project") throw invalidUpdate();
  // The env-write switch echoes this revision (#853); agents below contract 35 omit it.
  const savedRevision = o.savedRevision === undefined ? undefined : id(o.savedRevision);
  if (savedRevision !== undefined && !/^[a-f0-9]{64}$/.test(savedRevision)) throw invalidUpdate();
  return { services, ...(project ? { project } : {}), ...(savedRevision ? { savedRevision } : {}) };
}
