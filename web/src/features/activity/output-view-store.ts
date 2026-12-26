import type { ActionRun } from "@/domain/model";
import { renderMessage } from "@/data/message-code";
import { wireKey } from "@/data/wire-catalogue";
import { UPDATE_REASON_KEYS } from "@/data/wire-catalogue-update";
import { MESSAGE_CODE_KEYS } from "@/data/wire-catalogue-messages";
import type { AppLocale } from "@/domain/locale";
import { createTranslator } from "use-intl";
import { catalogs } from "@/app/i18n/catalog";
import { createStore, useStore } from "@/shared/lib/store";

export interface OutputView {
  open: boolean;
  onlyStderr: boolean;
}

/** Raw-output view state per action run, shared by toast dialog, action centre and deploy history. */
export const outputViewStore = createStore<Record<string, OutputView>>({});

export function useOutputView(runId: string, fallback: OutputView): [view: OutputView, update: (patch: Partial<OutputView>) => void, chosen: boolean] {
  const stored = useStore(outputViewStore, (s) => s[runId]);
  const view = stored ?? fallback;
  const update = (patch: Partial<OutputView>) => outputViewStore.set((s) => ({ ...s, [runId]: { ...(s[runId] ?? fallback), ...patch } }));
  return [view, update, stored !== undefined];
}

// These catalogue entries announce an outcome without diagnosing its cause.
const GENERIC_FAILURE_KEYS = new Set([
  "images.errors.update_self-failed",
  "images.errors.update_deploy-failed",
  "images.errors.restore_deploy-failed",
  "images.errors.runtime_interrupted",
  "images.errors.container_recreate-ambiguous",
  "images.errors.autoheal_interrupted",
  "images.errors.autoheal_restart-failed",
  "volumes.backupCodes.runtime_interrupted",
  "volumes.backupCodes.volume_operation-failed",
]);

const createFallbackTranslator = (locale: AppLocale) => createTranslator({ locale, messages: catalogs[locale] });
const translators = new Map<AppLocale, ReturnType<typeof createFallbackTranslator>>();
function translatorFor(locale: AppLocale) {
  let translator = translators.get(locale);
  if (!translator) {
    translator = createFallbackTranslator(locale);
    translators.set(locale, translator);
  }
  return translator;
}

function specificFailure(run: ActionRun, locale: AppLocale, errorCode?: string): boolean {
  if (!run.error || run.outcomeState === "unknown") return false;
  const code = errorCode ?? wireKey(UPDATE_REASON_KEYS, run.lifecycleCode);
  if (!code) return false;
  const key = wireKey(MESSAGE_CODE_KEYS, code) ?? code;
  if (GENERIC_FAILURE_KEYS.has(key) || key.endsWith("-unknown")) return false;
  const reason = key.startsWith("images.errors.") ||
    key.startsWith("containers.operationReasons.") ||
    key.startsWith("volumes.backupCodes.") ||
    key.startsWith("runMessages.codes.") ||
    key === "activity.runtime.busyBody" || key === "activity.runtime.cancellingConflictBody";
  if (!reason) return false;
  const translate = translatorFor(locale);
  return translate.has(key as never) && (!!errorCode || renderMessage({ code: key, params: {} }, locale) === run.error);
}

/**
 * Failed or unverified receipts need the raw evidence unless a concrete reason is already visible:
 * a mapped specific code, or (`serviceFailureShown`) a named service failure the surface renders.
 */
export function outputFallback(run: ActionRun, defaultOpen: boolean, locale: AppLocale, errorCode?: string, collapseKnownFailure = false, serviceFailureShown = false): OutputView {
  if (run.status !== "failed") return { open: defaultOpen, onlyStderr: false };
  if (!collapseKnownFailure) return { open: true, onlyStderr: false };
  const named = serviceFailureShown && run.outcomeState !== "unknown";
  return { open: !(named || specificFailure(run, locale, errorCode)), onlyStderr: false };
}
