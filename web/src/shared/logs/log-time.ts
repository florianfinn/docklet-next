// Source: docklet-next/docs/design/log-health-insights.md
// Revision: 0eb90bfa3ef60a786b02b25aeacad5118e692b40
// Retrieved: 2026-11-28
// License: Apache-2.0
// Deviations: Original local log time formatting for the M47 log views.

import { activeLocale, INTL_LOCALE } from "@/domain/locale";

import { formatTimeZone } from "@/domain/format";
import { zonedParts } from "@/domain/schedule";

const stamps = new Map<string, Intl.DateTimeFormat>();
/** Local date and time of a log instant, to the second (K-8). */
export function formatLogStamp(ms: number, withDate = true, timeZone = formatTimeZone()): string {
  if (!Number.isFinite(ms)) return "";
  const locale = INTL_LOCALE[activeLocale()], key = `${locale}|${timeZone}|${withDate}`;
  let format = stamps.get(key);
  if (!format) stamps.set(key, (format = new Intl.DateTimeFormat(locale, {
    timeZone,
    ...(withDate ? { day: "2-digit", month: "2-digit" } : {}),
    hour: "2-digit", minute: "2-digit", second: "2-digit",
  })));
  return format.format(new Date(ms));
}
/** "start – end" with the date written once when both ends share a day, or one instant when both share a second. */
export function formatLogSpan(first: number, last: number, timeZone = formatTimeZone()): string {
  const sameDay = zonedParts(new Date(first), timeZone).date === zonedParts(new Date(last), timeZone).date;
  const start = formatLogStamp(first, true, timeZone), end = formatLogStamp(last, !sameDay, timeZone);
  return start === formatLogStamp(last, true, timeZone) ? start : `${start} – ${end}`;
}
