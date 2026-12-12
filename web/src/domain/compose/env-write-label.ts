// Source: docklet-next/issues/840
// Revision: 0adb89176b23c68a1cc47682301628808cdc4296
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original M60 manual update hints and unsaved Compose label proposal.

import { isAlias, isMap, isScalar, isSeq, parseAllDocuments, visit } from "yaml";

export const ENV_WRITE_LABEL = "docklet.update.env-write";
export const ENV_WRITE_SNIPPET = `labels:\n  ${ENV_WRITE_LABEL}: "true"`;

/** Splice one block label; YAML is parsed for ranges, never serialized. Fail closed on ambiguous ownership. */
export function editEnvWriteLabel(text: string, service: string, allow: boolean): string | undefined {
  if (text.includes("\t")) return;
  const docs = parseAllDocuments(text);
  if (docs.length !== 1 || docs[0]!.errors.length) return;
  const doc = docs[0]!, root = doc.contents;
  if (!isMap(root) || root.flow || root.has("include")) return;
  const services = root.get("services", true);
  if (!isMap(services) || services.flow || services.anchor) return;
  const node = services.get(service, true);
  if (!isMap(node) || node.flow || node.has("extends")) return;
  let unsafe = false;
  visit(node, { Node(_key, n) { if ("anchor" in n && n.anchor || isAlias(n)) unsafe = true; }, Pair(_key, pair) { if (isScalar(pair.key) && pair.key.value === "<<") unsafe = true; } });
  if (unsafe) return;
  const labels = node.get("labels", true), eol = text.includes("\r\n") ? "\r\n" : "\n";
  const start = (offset: number) => text.lastIndexOf("\n", offset - 1) + 1;
  const end = (offset: number) => { const i = text.indexOf("\n", offset); return i < 0 ? text.length : i + 1; };
  const indent = (offset: number) => text.slice(start(offset), offset).match(/^ */)![0];
  const splice = (from: number, to: number, value: string) => text.slice(0, from) + value + text.slice(to);
  if (labels === undefined) {
    if (!allow) return text;
    const first = node.items[0]?.key;
    if (!isScalar(first) || !first.range) return;
    const at = start(first.range[0]), pad = indent(first.range[0]);
    return splice(at, at, `${pad}labels:${eol}${pad}  ${ENV_WRITE_LABEL}: "true"${eol}`);
  }
  if ((!isMap(labels) && !isSeq(labels)) || labels.flow || !labels.items.length) return;
  if (isMap(labels)) {
    const pair = labels.items.find(p => isScalar(p.key) && p.key.value === ENV_WRITE_LABEL);
    if (pair) {
      if (!isScalar(pair.key) || !pair.key.range || !isScalar(pair.value) || !pair.value.range || text.slice(pair.value.range[0], pair.value.range[1]).includes("\n")) return;
      if (!allow) {
        if (labels.items.length === 1) {
          const key = node.items.find(p => isScalar(p.key) && p.key.value === "labels")!.key;
          if (!isScalar(key) || !key.range) return;
          return splice(start(key.range[0]), end(pair.value.range[1]), "");
        }
        return splice(start(pair.key.range[0]), end(pair.value.range[1]), "");
      }
      if (pair.value.value === true || pair.value.value === "true") return text;
      // An empty value has no range to replace in place; the snippet covers it.
      if (pair.value.value === null || pair.value.range[0] === pair.value.range[1]) return;
      return splice(pair.value.range[0], pair.value.range[1], '"true"');
    }
  } else {
    const item = labels.items.find(n => isScalar(n) && typeof n.value === "string" && n.value.split("=")[0] === ENV_WRITE_LABEL);
    if (item) {
      if (!isScalar(item) || !item.range || text.slice(item.range[0], item.range[1]).includes("\n")) return;
      if (!allow) {
        const key = node.items.find(p => isScalar(p.key) && p.key.value === "labels")!.key;
        if (!isScalar(key) || !key.range) return;
        return splice(start(labels.items.length === 1 ? key.range[0] : item.range[0]), end(item.range[1]), "");
      }
      if (item.value === `${ENV_WRITE_LABEL}=true`) return text;
      return splice(item.range[0], item.range[1], `${ENV_WRITE_LABEL}=true`);
    }
  }
  if (!allow) return text;
  const first = isMap(labels) ? labels.items[0]!.key : labels.items[0];
  if (!isScalar(first) || !first.range) return;
  const at = start(first.range[0]), pad = indent(first.range[0]);
  return splice(at, at, `${pad}${isSeq(labels) ? "- " : ""}${ENV_WRITE_LABEL}${isSeq(labels) ? "=true" : ': "true"'}${eol}`);
}
