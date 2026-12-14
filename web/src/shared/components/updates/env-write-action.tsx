// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { useId, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import { useTranslations } from "use-intl";
import { isMap, isSeq, parseDocument } from "yaml";
import type { ImageBinding } from "@/data/http/update-binding";
import type { StackDetail } from "@/domain/model";
import { useCapability } from "@/data/use-capability";
import { editEnvWriteGroup, editEnvWriteLabel, ENV_WRITE_LABEL, ENV_WRITE_SNIPPET } from "@/domain/compose/env-write-label";
import { Button } from "@/shared/ui/button";
import { Switch } from "@/shared/ui/switch";

type DraftStack = Pick<StackDetail, "id" | "compose" | "filesUnavailable">;

function useOpenEnvWriteDraft(stack: DraftStack) {
  const navigate = useNavigate();
  return (compose: string) => {
    void navigate(`/stacks/${encodeURIComponent(stack.id)}?tab=editor`, {
      state: { envWriteDraft: { stackId: stack.id, base: stack.compose, compose } },
    });
  };
}

/** Produces a reviewable editor draft only; saving remains an operator gesture. */
export function EnvWriteAction({ stack, service, binding, close }: { binding?: ImageBinding; stack: DraftStack; service: string; close: () => void }) {
  const t = useTranslations("common.stackUpdates"), openDraft = useOpenEnvWriteDraft(stack);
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
    openDraft(compose);
  }}>{t(allow ? (binding?.path ? "envWriteAllow" : "envWriteAllowAny") : "envWriteStop", { variable, file: binding?.path ?? "" })}</Button>{snippet && <div role="status"><p>{t(allow ? "envWriteManual" : "envWriteManualRemove", { service })}</p><pre>{manual}</pre><Button onClick={() => { void navigator.clipboard?.writeText(manual).then(() => setCopied(true), () => setCopied(false)); }}>{t(copied ? "envWriteCopied" : "envWriteCopy")}</Button></div>}</div>;
}


/** Opens one draft that allows the variable for every service using it; the backend writes it only for all of them. */
export function EnvWriteGroupAction({ stack, services, variable, path, close }: { stack: DraftStack; services: readonly string[]; variable: string; path?: string; close: () => void }) {
  const t = useTranslations("common.stackUpdates"), openDraft = useOpenEnvWriteDraft(stack);
  const edit = useCapability("saveStackFiles", { kind: "stack", id: stack.id });
  const [manual, setManual] = useState(false), [copied, setCopied] = useState(false);
  return <div className="flex flex-col items-start gap-2">
    <Button variant="outline" className="h-auto whitespace-normal text-left" disabled={!edit.available || stack.filesUnavailable} title={edit.reason} onClick={() => {
      const compose = editEnvWriteGroup(stack.compose, services, true);
      if (compose === undefined) { setManual(true); return; }
      close();
      openDraft(compose);
    }}>{t(path ? "envWriteAllow" : "envWriteAllowAny", { variable, file: path ?? "" })}</Button>
    {services.length > 1 && <p className="text-muted-foreground">{t("envWriteGroup", { services: services.join(", ") })}</p>}
    {manual && <div role="status" className="flex flex-col gap-2">
      {services.map(service => <p key={service}>{t("envWriteManual", { service })}</p>)}
      <pre className="whitespace-pre-wrap break-words">{ENV_WRITE_SNIPPET}</pre>
      <Button size="sm" variant="outline" className="self-start" onClick={() => { void navigator.clipboard?.writeText(ENV_WRITE_SNIPPET).then(() => setCopied(true), () => setCopied(false)); }}>{t(copied ? "envWriteCopied" : "envWriteCopy")}</Button>
    </div>}
  </div>;
}

/** The switch reflects saved Compose. A gesture only opens a draft or reveals manual edits. */
export function EnvWriteSwitchRow({ stack, services, allowed = false, conflict = false, children }: {
  stack: DraftStack; services: readonly string[]; allowed?: boolean; conflict?: boolean; children: ReactNode;
}) {
  const t = useTranslations("common.stackUpdates"), openDraft = useOpenEnvWriteDraft(stack);
  const edit = useCapability("saveStackFiles", { kind: "stack", id: stack.id });
  const controlId = useId();
  const [manualBase, setManualBase] = useState<string>(), [copied, setCopied] = useState(false);
  const snippet = allowed ? ENV_WRITE_LABEL : ENV_WRITE_SNIPPET;
  const label = t(allowed ? "approvalAllowed" : "approvalSwitch");
  return (
    <li className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 gap-y-2 rounded-md border p-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)_minmax(0,1fr)_auto]">
      {children}
      <label htmlFor={controlId} className="col-start-2 row-start-1 flex items-start gap-2 text-right sm:col-start-4 sm:items-center">
        <span className="max-w-32">{label}</span>
        <Switch id={controlId} checked={allowed} disabled={conflict || !edit.available || stack.filesUnavailable}
          title={edit.reason} aria-describedby={conflict ? `${controlId}-conflict` : undefined}
          onCheckedChange={(checked) => {
            const compose = editEnvWriteGroup(stack.compose, services, checked);
            if (compose === undefined) {
              setManualBase(stack.compose);
              setCopied(false);
              return;
            }
            openDraft(compose);
          }} />
      </label>
      {conflict && <p id={`${controlId}-conflict`} className="col-span-full text-muted-foreground">{t("approvalConflict")}</p>}
      {manualBase === stack.compose && (
        <div role="status" className="col-span-full flex min-w-0 flex-col gap-2">
          {services.map((service) => (
            <div key={service}>
              <p>{t(allowed ? "envWriteManualRemove" : "envWriteManual", { service })}</p>
              <pre className="whitespace-pre-wrap break-words">{snippet}</pre>
            </div>
          ))}
          <Button size="sm" variant="outline" className="self-start" onClick={() => {
            void navigator.clipboard?.writeText(snippet).then(() => setCopied(true), () => setCopied(false));
          }}>{t(copied ? "envWriteCopied" : "envWriteCopy")}</Button>
        </div>
      )}
    </li>
  );
}
