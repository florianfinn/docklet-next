import type { ScannedImage, Severity, Tone } from "@/domain/model";

export const SEVERITIES: { key: Severity; tone: Tone; color: string }[] = [
  { key: "critical", tone: "err", color: "var(--destructive)" },
  { key: "high", tone: "orange", color: "var(--orange)" },
  { key: "medium", tone: "warn", color: "var(--warning)" },
  { key: "low", tone: "lime", color: "var(--lime)" },
  { key: "unknown", tone: "gray", color: "var(--muted-foreground)" },
];

export function totalOf(i: ScannedImage): number {
  return i.counts.critical + i.counts.high + i.counts.medium + i.counts.low + (i.counts.unknown ?? 0);
}

export function weightOf(i: ScannedImage): number {
  return i.counts.critical * 1000 + i.counts.high * 50 + i.counts.medium * 5 + i.counts.low;
}
