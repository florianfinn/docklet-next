// Source: docklet-next/web/public/app.webmanifest
// Revision: daa574018beaea5d453da1f4572ad473bf51ad59
// Retrieved: 2026-12-06
// License: Apache-2.0
// Deviations: Original per-device install control for the web app (#792).

import { AppWindow } from "lucide-react";
import { useState } from "react";
import { useTranslations } from "use-intl";

import { promptInstall, useInstallState } from "@/shared/lib/install-prompt";
import { Button } from "@/shared/ui/button";

/** Installs Docklet as an app on this device, or explains the browser's own way when it offers none. */
export function InstallAppCard() {
  const t = useTranslations("settings.installApp"), state = useInstallState(), [busy, setBusy] = useState(false);
  return <section aria-labelledby="install-app" className="flex flex-col gap-3 rounded-xl border bg-card p-6">
    <h2 id="install-app" className="flex items-center gap-2 text-base font-semibold"><AppWindow aria-hidden className="size-4" />{t("title")}</h2>
    <p className="text-sm text-muted-foreground">{t(state)}</p>
    {state === "available" && <Button type="button" className="w-fit" disabled={busy} onClick={() => { setBusy(true); void promptInstall().finally(() => setBusy(false)); }}>{t("action")}</Button>}
  </section>;
}
