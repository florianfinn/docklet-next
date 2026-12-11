// Source: docklet-next/issues/594
// Revision: 5e9ccaf032b1101b949f0ccbcb9dfd73b9541f9d
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Binding refusal sentence moved out of binding-refusal.tsx so error texts and action surfaces share it.

import { useCallback } from "react";
import { useTranslations } from "use-intl";
import type { ImageBinding } from "@/data/http/update-binding";
import { IMAGE_BINDING_KEYS } from "@/data/wire-catalogue-update";

/** Formats a binding refusal as one sentence: "Update not offered: <reason>". */
export function useBindingText() {
  const t = useTranslations(), check = useTranslations("containers.updateCheck");
  return useCallback((binding?: ImageBinding) => {
    let reason = binding?.reason === "outside-project" && binding.path ? t("images.errors.binding_outside-project-named", { path: binding.path })
      : binding ? t(IMAGE_BINDING_KEYS[binding.reason], { service: binding.service ?? "", variable: binding.variable ?? "—" }) : check("generic");
    if (binding?.scope === "service" && !["variable-reference", "variable-shape", "variable-external", "variable-shared", "digest-pinned", "build-service", "shared-image-anchor"].includes(binding.reason)) reason = check("serviceReason", { service: binding.service ?? "", reason });
    return check("notOffered", { reason });
  }, [t, check]);
}
