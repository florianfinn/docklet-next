// Source: docklet-next/issues/782
// Revision: 9d7b5f08bd2404a2a3e39716aad14dbb07e33f6d
// Retrieved: 2026-12-05
// License: Apache-2.0
// Deviations: Original best-effort redaction of live probe output for the run dialog.

// Names that mark the following value as a credential (header, key=value, JSON key or CLI flag).
const KEY = "[\\w-]*(?:token|passw(?:or)?d|pwd|secret|api[-_]?key|access[-_]?key|auth)[\\w-]*";
// Double-quoted (JSON) values may contain escaped quotes; single quotes are literal, as in a shell.
// The alternatives are linear, so no backtracking blow-up.
const VALUE = "(?:\"(?:[^\"\\\\]|\\\\.)*\"|'[^']*'|[^\\s&;,}]+)";

/** Redact before collapsing/truncating, so a cut never exposes part of a secret. */
export function safeProbeOutput(output: string): string {
  return output
    .replace(/([a-z][a-z0-9+.-]*:\/\/)[^\s/@]+@/gi, "$1•••@")
    .replace(/(Authorization\s*:\s*)[^\r\n]*/gi, "$1•••")
    .replace(/\b(Bearer|Basic)\s+[\w.~+/=-]+/gi, "$1 •••")
    .replace(new RegExp(`(["']?${KEY}["']?\\s*[:=]\\s*)${VALUE}`, "gi"), "$1•••")
    .replace(new RegExp(`((?:^|\\s)--?${KEY}\\s+)${VALUE}`, "gi"), "$1•••")
    .replace(/\s+/g, " ").trim();
}
