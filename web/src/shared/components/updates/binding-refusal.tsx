// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original bilingual concrete binding refusal consumer; #735 names the outside-project input; shared sentence for action surfaces, shown as a warning.

import { TriangleAlert } from "lucide-react";
import type { ImageBinding } from "@/data/http/update-binding";
import { Alert, AlertDescription } from "@/shared/ui/alert";
import { useBindingText } from "./binding-text";

export function BindingRefusal({ binding }: { binding?: ImageBinding }) {
  const text = useBindingText();
  return <Alert role="status" className="border-warning/40 bg-warning/8"><TriangleAlert className="text-warning" /><AlertDescription>{text(binding)}</AlertDescription></Alert>;
}
