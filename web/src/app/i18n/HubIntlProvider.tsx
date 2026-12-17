// Source: docklet-next/issues/475
// Revision: fc459c1f0064b0c9f408ae8ad9efb3ad662073d3
// Retrieved: 2026-12-16
// License: Apache-2.0
// Deviations: Original M62 hub time-zone bridge.

import type { ReactNode } from "react";
import { IntlProvider } from "use-intl";
import { setFormatTimeZone } from "@/domain/format";
import { useHubTimeZone } from "@/shared/hooks/use-hub-time-zone";
import { useAppLocale } from "./locale-store";
import { catalogs } from "./catalog";

/**
 * Publish the zone before descendants format their data during this render. The formatter zone is one module value:
 * the app mounts exactly one provider, and the last rendered provider wins.
 */
export function HubIntlProvider({ children }: { children: ReactNode }) {
  const locale = useAppLocale();
  const timeZone = useHubTimeZone();
  setFormatTimeZone(timeZone);
  return <IntlProvider locale={locale} messages={catalogs[locale]} timeZone={timeZone}>{children}</IntlProvider>;
}
