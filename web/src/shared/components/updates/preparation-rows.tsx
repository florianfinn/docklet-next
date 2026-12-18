// Source: docklet-next/issues/871
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 per-service check states of a pending stack update.

import { useTranslations } from "use-intl";
import type { PreparationRow } from "@/data/http/update-preparation";
import { PREPARATION_STATE_KEYS } from "@/data/wire-catalogue-update";

export function PreparationRows({ rows }: { rows: PreparationRow[] }) {
  const t = useTranslations();
  return <ul aria-label={t("common.stackUpdates.preparationList")} className="space-y-1 text-sm">
    {rows.map(({ name, state }) => {
      const label = t(PREPARATION_STATE_KEYS[state]);
      return <li key={name} aria-label={t("common.stackUpdates.preparationRow", { service: name, state: label })} className="flex min-w-0 items-center justify-between gap-3">
        <span className="min-w-0 truncate font-medium">{name}</span>
        <span className={state === "failed" ? "shrink-0 text-destructive" : "shrink-0 text-muted-foreground"}>{label}</span>
      </li>;
    })}
  </ul>;
}
