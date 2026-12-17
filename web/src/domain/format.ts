import { enCommon } from "@/shared/messages/en";
import { deCommon } from "@/shared/messages/de";
import { activeLocale, formatNumber, INTL_LOCALE } from "./locale";

export { formatNumber };

let timeZone = "UTC";
export function setFormatTimeZone(zone: string) { timeZone = zone; }
export function formatTimeZone() { return timeZone; }

const formatters = new Map<string, Intl.DateTimeFormat | Intl.RelativeTimeFormat>();

function dateFormat(options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const locale = INTL_LOCALE[activeLocale()];
  const key = `${locale}|${timeZone}|d|${JSON.stringify(options)}`;
  let f = formatters.get(key) as Intl.DateTimeFormat | undefined;
  if (!f) formatters.set(key, (f = new Intl.DateTimeFormat(locale, { ...options, timeZone })));
  return f;
}

function relativeFormat(): Intl.RelativeTimeFormat {
  const locale = INTL_LOCALE[activeLocale()];
  let f = formatters.get(`${locale}|r`) as Intl.RelativeTimeFormat | undefined;
  if (!f) formatters.set(`${locale}|r`, (f = new Intl.RelativeTimeFormat(locale, { numeric: "auto" })));
  return f;
}

export function formatTime(iso: string, seconds = false): string {
  return dateFormat(seconds ? { hour: "2-digit", minute: "2-digit", second: "2-digit" } : { hour: "2-digit", minute: "2-digit" }).format(new Date(iso));
}

export function formatDate(iso: string): string {
  return dateFormat({ day: "2-digit", month: "2-digit" }).format(new Date(iso));
}

export function formatDateTime(iso: string): string {
  return dateFormat({ day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }).format(new Date(iso));
}

const BUILD_STAMPS: Intl.DateTimeFormatOptions[] = [
  { day: "2-digit", month: "2-digit" },
  { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" },
  { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" },
];
const INSTANT: Intl.DateTimeFormatOptions = { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" };

/** The shortest date that tells one build apart from another, down to the second; the year only when nothing else differs. */
export function formatDistinctDate(iso: string, other?: string): string {
  const at = new Date(iso);
  for (const options of BUILD_STAMPS) {
    const f = dateFormat(options);
    if (!other || f.format(at) !== f.format(new Date(other))) return f.format(at);
  }
  return formatInstant(iso);
}

/** A full instant with year and seconds, for hover titles. */
export function formatInstant(iso: string): string {
  return dateFormat(INSTANT).format(new Date(iso));
}

export function formatRelative(iso: string, now = Date.now()): string {
  const w = (activeLocale() === "de" ? deCommon : enCommon).relativeTime;
  const rtf = relativeFormat();
  const diff = new Date(iso).getTime() - now;
  if (!Number.isFinite(diff)) return "–";
  const abs = Math.abs(diff);
  if (abs < 45_000) return diff <= 0 ? w.justNow : w.soon;
  if (abs < 3_600_000) return rtf.format(Math.round(diff / 60_000), "minute");
  if (abs < 86_400_000) return rtf.format(Math.round(diff / 3_600_000), "hour");
  return rtf.format(Math.round(diff / 86_400_000), "day");
}

/** "in 3 h 12 min" style countdown for schedules. */
export function formatCountdown(iso: string, now = Date.now()): string {
  const w = (activeLocale() === "de" ? deCommon : enCommon).relativeTime;
  const ms = Math.max(0, new Date(iso).getTime() - now);
  const min = Math.round(ms / 60_000);
  if (min < 1) return w.now;
  if (min < 60) return `in ${min} min`;
  const h = Math.floor(min / 60);
  const m = min % 60;
  if (h < 24) return m ? `in ${h} h ${m} min` : `in ${h} h`;
  const d = Math.floor(h / 24);
  return `in ${d} ${d === 1 ? w.day : w.days}`;
}

export function formatMem(mb: number): string {
  if (mb >= 1024) return `${formatNumber(mb / 1024, { maximumFractionDigits: 1 })} GB`;
  return `${Math.round(mb)} MB`;
}

export function formatGb(gb: number): string {
  if (gb >= 1000) return `${formatNumber(gb / 1000, { maximumFractionDigits: 1 })} TB`;
  return `${Math.round(gb)} GB`;
}

export function formatPercent(value: number): string {
  return `${Math.round(value)}${activeLocale() === "de" ? " " : ""}%`;
}

export function formatPorts(ports: { host?: string; container: string; protocol?: string }[]): string {
  return ports.map((p) => (p.host ? `${p.host}→${p.container}` : p.container) + (p.protocol === "udp" ? "/udp" : "")).join(", ");
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${formatNumber(v, { maximumFractionDigits: v < 10 ? 1 : 0 })} ${units[i]}`;
}
