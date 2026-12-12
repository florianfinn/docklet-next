// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { useState } from "react";
import { useNavigate } from "react-router";
import { useTranslations } from "use-intl";
import { isMap, isSeq, parseDocument } from "yaml";
import type { ImageBinding } from "@/data/http/update-binding";
import type { StackDetail } from "@/domain/model";
import { useCapability } from "@/data/use-capability";
import { editEnvWriteLabel, ENV_WRITE_LABEL, ENV_WRITE_SNIPPET } from "@/domain/compose/env-write-label";
import { Button } from "@/shared/ui/button";

/** Produces a reviewable editor draft only; saving remains an operator gesture. */
export function EnvWriteAction({ stack, service, binding, close }: { binding?: ImageBinding; stack: Pick<StackDetail, "id" | "compose" | "filesUnavailable">; service: string; close: () => void }) {
  const t = useTranslations("common.stackUpdates"), navigate = useNavigate();
  const edit = useCapability("saveStackFiles", { kind: "stack", id: stack.id });
  const [snippet, setSnippet] = useState(false), [copied, setCopied] = useState(false);
  let image: unknown, labels: unknown;
  try {
    const node = parseDocument(stack.compose).getIn(["services", service]);
    if (isMap(node)) {
      image = node.get("image");
      const rawLabels = node.get("labels");
      if (isMap(rawLabels) || isSeq(rawLabels)) labels = rawLabels.toJSON();
    }
  } catch { /* Invalid source falls back to the manual snippet when binding metadata exists. */ }
  const match = typeof image === "string" ? image.match(/^(?:[^$@\s]+:)?\$(?:\{([A-Za-z_][A-Za-z0-9_]*)(?::?[-?][^}$]*)?\}|([A-Za-z_][A-Za-z0-9_]*))$/) : null;
  const allowed = Array.isArray(labels) ? labels.some(v => String(v) === `${ENV_WRITE_LABEL}=true`) : !!labels && typeof labels === "object" && ENV_WRITE_LABEL in labels && String((labels as Record<string, unknown>)[ENV_WRITE_LABEL]) === "true";
  // "Allow" needs the hub's rewritable-shape proof; "Stop" only needs the label that is present.
  if (allowed ? !match && !binding?.variable : !(binding?.reason === "variable-reference" && binding.shape && binding.variable)) return null;
  const variable = binding?.variable ?? (match![1] ?? match![2])!;
  const allow = !allowed;
  const manual = allow ? ENV_WRITE_SNIPPET : `${ENV_WRITE_LABEL}`;
  return <div><Button variant="outline" disabled={!edit.available || stack.filesUnavailable} title={edit.reason} onClick={() => {
    const compose = editEnvWriteLabel(stack.compose, service, allow);
    if (compose === undefined) { setSnippet(true); return; }
    close();
    void navigate(`/stacks/${encodeURIComponent(stack.id)}?tab=editor`, { state: { envWriteDraft: { stackId: stack.id, base: stack.compose, compose } } });
  }}>{t(allow ? (binding?.path ? "envWriteAllow" : "envWriteAllowAny") : "envWriteStop", { variable, file: binding?.path ?? "" })}</Button>{snippet && <div role="status"><p>{t(allow ? "envWriteManual" : "envWriteManualRemove", { service })}</p><pre>{manual}</pre><Button onClick={() => { void navigator.clipboard?.writeText(manual).then(() => setCopied(true), () => setCopied(false)); }}>{t(copied ? "envWriteCopied" : "envWriteCopy")}</Button></div>}</div>;
}
