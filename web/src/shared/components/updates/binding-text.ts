// Source: docklet-next/issues/594
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Binding refusal sentence moved out of binding-refusal.tsx so error texts and action surfaces share it. M60 #840: availability with manual variable hints.

import { useCallback } from "react";
import { useTranslations } from "use-intl";
import type { UpdateInfo } from "@/domain/model";
import { imageRef } from "@/domain/updates";
import type { ImageBinding } from "@/data/http/update-binding";
import { IMAGE_BINDING_KEYS } from "@/data/wire-catalogue-update";

/** Formats a binding refusal as one sentence: "Update not offered: <reason>". */
export function useBindingText() {
  const t = useTranslations(), check = useTranslations("containers.updateCheck");
  return useCallback((binding?: ImageBinding, update?: UpdateInfo) => {
    if (binding?.reason.startsWith("variable-") && update && (update.state === "version" || update.state === "rebuild")) {
      // A same-tag rebuild needs no variable change; Pull & Redeploy is the instruction for every variable reason.
      if (update.state === "rebuild") return t("common.stackUpdates.manualRebuild");
      if (binding.reason !== "variable-reference") return t("common.stackUpdates.manualImage", { version: update.latest.tag, service: binding.service ?? "" });
      if (binding.shape && binding.variable) {
        const value = binding.shape === "tag" ? update.latest.tag : imageRef({ ...update.current, tag: update.latest.tag });
        return t(binding.path ? "common.stackUpdates.manualVariableFile" : "common.stackUpdates.manualVariable", { version: update.latest.tag, variable: binding.variable, value, file: binding.path ?? "" });
      }
    }
    let reason = binding?.reason === "outside-project" && binding.path ? t("images.errors.binding_outside-project-named", { path: binding.path })
      : binding ? t(IMAGE_BINDING_KEYS[binding.reason], { service: binding.service ?? "", variable: binding.variable ?? "—" }) : check("generic");
    if (binding?.scope === "service" && !["variable-reference", "variable-shape", "variable-external", "variable-shared", "digest-pinned", "build-service", "shared-image-anchor"].includes(binding.reason)) reason = check("serviceReason", { service: binding.service ?? "", reason });
    return check("notOffered", { reason });
  }, [t, check]);
}
