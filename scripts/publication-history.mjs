import { readFileSync } from "node:fs";
import { git } from "./repository.mjs";

// Include every scanner module and tracked policy input. The dependency-closure
// test prevents new imports from silently bypassing full-history rescans.
export const PUBLICATION_RULES = [
  "scripts/check-publication.mjs",
  "scripts/repository.mjs",
  "scripts/commit-subject.mjs",
  "scripts/publication-*.mjs",
  "scripts/publication-*.json",
];
export function isPublicationRule(path) {
  return PUBLICATION_RULES.some((rule) => rule.includes("*")
    ? path.startsWith(rule.split("*")[0]) && path.endsWith(rule.split("*")[1])
    : path === rule);
}
const validSHA = (value) => typeof value === "string" && /^[a-f0-9]{40}$/.test(value);
export function historyRevisions(root, args, env = process.env, command = git) {
  const explicit = args.filter((arg) => /^[a-f0-9]{40}(?:\.\.[a-f0-9]{40})?$/.test(arg));
  if (explicit.length) return explicit;
  if (!["pull_request", "push"].includes(env.GITHUB_EVENT_NAME)) return ["--all"];
  const event = JSON.parse(readFileSync(env.GITHUB_EVENT_PATH, "utf8"));
  let base, head;
  if (env.GITHUB_EVENT_NAME === "pull_request") {
    base = event.pull_request?.base?.sha;
    head = event.pull_request?.head?.sha;
    if (!validSHA(base) || !validSHA(head)) throw new Error("invalid-pull-request-range");
  } else {
    base = event.before;
    head = event.after;
    if (!validSHA(head) || (base !== undefined && !validSHA(base))) throw new Error("invalid-push-range");
    if (base === undefined || /^0{40}$/.test(base)) return ["--all"];
    try { command(["merge-base", "--is-ancestor", base, head], root); }
    catch { return ["--all"]; }
  }
  const range = `${base}..${head}`;
  // Inspect each commit's delta, not just the endpoints: a rule changed and
  // reverted within the range must still trigger a rescan.
  const changed = command(["log", "--format=", "--name-only", "--no-renames", "-z", "--diff-merges=first-parent", range], root);
  // A full rescan of a PR covers the history it would merge, as before this rule.
  if (changed.split("\0").some((path) => isPublicationRule(path.replace(/^\n+/, "")))) return env.GITHUB_EVENT_NAME === "pull_request" ? [head] : ["--all"];
  return [range];
}
