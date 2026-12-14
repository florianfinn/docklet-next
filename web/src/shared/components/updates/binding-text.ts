// Source: docklet-next/issues/594
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Binding refusal sentence moved out of binding-refusal.tsx so error texts and action surfaces share it. M60 #840: availability with manual variable hints.

import { useCallback } from "react";
import { useTranslations } from "use-intl";
import type { Service, UpdateInfo } from "@/domain/model";
import type { UpdateEligibility } from "@/domain/stack-updates";
import { imageRef } from "@/domain/updates";
import type { ImageBinding } from "@/data/http/update-binding";
import { IMAGE_BINDING_KEYS } from "@/data/wire-catalogue-update";

/** The proposed file value for a rewritable version binding. Rebuilds need no variable edit. */
export function variableTarget(binding: ImageBinding, update?: UpdateInfo): string | undefined {
  if (binding.reason !== "variable-reference" || !binding.variable || !binding.shape || update?.state !== "version") return;
  return binding.shape === "tag" ? update.latest.tag : imageRef({ ...update.current, tag: update.latest.tag });
}

interface ApprovalGroup {
  key: string;
  variable: string;
  path?: string;
  /** Every refused user of the variable: the backend writes it only for all of them (lifecycle_env.go). */
  services: string[];
  /** Members with a pending update that need this approval. */
  pending: string[];
  targets: Set<string>;
  /** Half a shared write is never offered: differing targets, a member without a pending target or in drift, or a user outside the rows. */
  conflict: boolean;
}

/** The eligibility rows are the membership. Binding.sharedWith is a capped preview. */
export function approvalGroups(eligibility: UpdateEligibility | undefined, services: readonly Pick<Service, "name" | "update">[]): ApprovalGroup[] {
  if (!eligibility || eligibility.project) return [];
  const observed = new Map(services.map(service => [service.name, service.update]));
  const groups = new Map<string, ApprovalGroup & { shared: Set<string>; incomplete: boolean }>();
  for (const { binding, eligible, service } of eligibility.services) {
    if (eligible || !binding?.variable) continue;
    const update = observed.get(service);
    const target = update?.runningImageRefs?.length ? undefined : variableTarget(binding, update);
    const { variable, path, shape } = binding;
    const key = JSON.stringify([variable, path, shape]);
    let group = groups.get(key);
    if (!group) {
      group = { key, variable, path, services: [], pending: [], targets: new Set(), conflict: false, shared: new Set(), incomplete: false };
      groups.set(key, group);
    }
    group.services.push(service);
    for (const peer of binding.sharedWith ?? []) group.shared.add(peer);
    if (target === undefined) group.incomplete = true;
    else { group.pending.push(service); group.targets.add(target); }
  }
  return [...groups.values()].filter((group) => group.pending.length > 0).map(({ shared, incomplete, ...group }) => ({
    ...group,
    conflict: incomplete || group.targets.size > 1 || [...shared].some((peer) => !group.services.includes(peer)),
  }));
}

/** Formats a binding refusal as one sentence: "Update not offered: <reason>". */
export function useBindingText() {
  const t = useTranslations(), check = useTranslations("containers.updateCheck");
  return useCallback((binding?: ImageBinding, update?: UpdateInfo) => {
    if (binding?.reason.startsWith("variable-") && update && (update.state === "version" || update.state === "rebuild")) {
      // A same-tag rebuild needs no variable change; Pull & Redeploy is the instruction for every variable reason.
      if (update.state === "rebuild") return t("common.stackUpdates.manualRebuild");
      if (binding.reason !== "variable-reference") return t("common.stackUpdates.manualImage", { version: update.latest.tag, service: binding.service ?? "" });
      const value = variableTarget(binding, update);
      if (value !== undefined && binding.variable) {
        return t(binding.path ? "common.stackUpdates.manualVariableFile" : "common.stackUpdates.manualVariable", { version: update.latest.tag, variable: binding.variable, value, file: binding.path ?? "" });
      }
    }
    let reason = binding?.reason === "outside-project" && binding.path ? t("images.errors.binding_outside-project-named", { path: binding.path })
      : binding ? t(IMAGE_BINDING_KEYS[binding.reason], { service: binding.service ?? "", variable: binding.variable ?? "—" }) : check("generic");
    if (binding?.scope === "service" && !["variable-reference", "variable-shape", "variable-external", "variable-shared", "digest-pinned", "build-service", "shared-image-anchor"].includes(binding.reason)) reason = check("serviceReason", { service: binding.service ?? "", reason });
    return check("notOffered", { reason });
  }, [t, check]);
}
