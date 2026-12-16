// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5cb649fa7d72146ff0a078f5d6c7ea5c5b3e8454
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Original live update UI for issue #231.

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslations } from "use-intl";
import { isCancelledError } from "@tanstack/react-query";
import { useAdapter } from "@/data/use-adapter";
import { isRunBusy } from "@/data/run-gate";
import { identityLifetime } from "@/data/identity-lifetime";
import { useImageError } from "@/features/images/use-image-error";
import type { ImageBinding } from "@/data/http/update-binding";
import { AdapterOutcomeError } from "@/data/capability";

/** `unknownText` marks a repeatable action (a manual check): an unknown outcome
 * shows that text and leaves the control usable instead of blocking it. */
export function useUpdateAction(ownerKey = "", unknownText?: string, formatError?: (error: unknown) => string | undefined) {
  const adapter = useAdapter(), errorText = useImageError(), t = useTranslations("activity.runtime");
  const [binding, setBinding] = useState<ImageBinding>();
  const [error, setError] = useState<string>(), [busy, setBusy] = useState(false), [blocked, setBlocked] = useState(false);
  const [intentOwner, setIntentOwner] = useState(ownerKey);
  const sequence = useRef(0), mounted = useRef(true), currentOwner = useRef(ownerKey);
  useLayoutEffect(() => { if (currentOwner.current !== ownerKey) { ++sequence.current; currentOwner.current = ownerKey; } }, [ownerKey]);
  useEffect(() => {
    const supersede = () => { ++sequence.current; };
    mounted.current = true;
    const off = identityLifetime(adapter).listen(() => { supersede(); setError(undefined); setBinding(undefined); setBusy(false); setBlocked(false); });
    return () => { mounted.current = false; supersede(); off(); };
  }, [adapter]);
  const reset = () => { ++sequence.current; setError(undefined); setBinding(undefined); setBusy(false); setBlocked(false); };
  async function run<T>(action: () => Promise<T>, done?: (value: T) => void, failed?: (error: unknown) => void) {
    const ticket = ++sequence.current, life = identityLifetime(adapter), generation = life.version(), owner = currentOwner.current;
    const owns = () => currentOwner.current === owner && mounted.current && ticket === sequence.current && generation === life.version() && life.active();
    setIntentOwner(owner); setBusy(true); setError(undefined); setBinding(undefined); setBlocked(false);
    try { const result = await action(); if (owns()) done?.(result); }
    catch (e) {
      if (!owns() || isCancelledError(e)) return;
      const outcome = e instanceof AdapterOutcomeError ? e.outcome : undefined;
      const error = outcome?.kind === "error" ? outcome : undefined;
      const unknown = error?.code === "runtime.admission-unknown" || error?.code === "runtime.outcome-unknown";
      setBinding(error?.binding);
      if (error?.status === 403 || error?.status === 401 || (unknown && unknownText === undefined)) setBlocked(true);
      failed?.(e);
      if (unknown && unknownText !== undefined) setError(unknownText);
      else if (isRunBusy(e)) setError(t("busyBody"));
      else if (error?.code === "runtime.admission-unknown") setError(t("ambiguous"));
      else if (outcome?.kind === "conflict") setError(t(outcome.code === "run.cancelling" ? "cancellingConflictBody" : outcome.code === "run.request-mismatch" ? "mismatch" : "busyBody"));
      else setError(formatError?.(e) ?? errorText(e));
    }
    finally { if (owns()) setBusy(false); }
  }
  return { binding: intentOwner === ownerKey ? binding : undefined, error: intentOwner === ownerKey ? error : undefined, busy: intentOwner === ownerKey && (busy || blocked), pending: intentOwner === ownerKey && busy, run, reset };
}
