// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original bilingual concrete binding refusal consumer; #735 names the outside-project input; shared sentence for action surfaces, shown as a warning. M60 #840: variable-bound refusals show availability and the manual hint.

import type { Stack, UpdateInfo } from "@/domain/model";
import { RebuildDeployButton } from "./rebuild-deploy";
import { TriangleAlert } from "lucide-react";
import type { ImageBinding } from "@/data/http/update-binding";
import { Alert, AlertDescription } from "@/shared/ui/alert";
import { useBindingText } from "./binding-text";

/** `rebuild={false}` leaves the rebuild action to a surface that shows one for the stack. */
export function BindingRefusal({ binding, stack, update, rebuild: offerRebuild = true }: { binding?: ImageBinding; stack?: Stack; update?: UpdateInfo; rebuild?: boolean }) {
  const text = useBindingText();
  // A build service keeps its refusal reason; the action follows it when the stack can rebuild.
  const rebuild = offerRebuild && binding?.reason === "build-service" && stack?.hasBuildDirective;
  return <Alert role="status" className="border-warning/40 bg-warning/8"><TriangleAlert className="text-warning" /><AlertDescription className="flex flex-wrap items-center gap-2"><span>{text(binding, update ?? stack?.services.find(s => s.name === binding?.service)?.update)}</span>{rebuild && <RebuildDeployButton stack={stack} />}</AlertDescription></Alert>;
}
