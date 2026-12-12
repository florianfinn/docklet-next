// Source: docklet-hub/scripts/check-publication.mjs
// Revision: a4484c910bb5d6a8f8df97b4f23f4ee5e6359081
// Retrieved: 2026-10-13
// License: Apache-2.0
// Deviations: Node-only staged/worktree/history scans, strict identities, local denylist, sanitized failures, exact commit-message exceptions and stale policy entries reported for the current tree only, incremental CI history and per-run file memoization.
import { readFileSync, existsSync } from "node:fs";
import { resolve } from "node:path";
import { files, git, main, run, finish } from "./repository.mjs";
import { inspectText, inspectPath, safePath, publicIdentity } from "./publication-patterns.mjs";
import { ALLOWLIST_PATH, reviewedFindings, parseAllowlist } from "./publication-allowlist-core.mjs";
import { historyRevisions } from "./publication-history.mjs";
import { subjectAccepted } from "./commit-subject.mjs";
export { inspectText } from "./publication-patterns.mjs";

export function loadDenylist(root) {
  const path = resolve(root, ".publication-denylist.local.json");
  if (!existsSync(path)) return [];
  const list = JSON.parse(readFileSync(path, "utf8"));
  if (!Array.isArray(list) || list.some((v) => typeof v !== "string" || !v.trim()))
    throw new Error("denylist-format");
  return list;
}
function inspectFiles(list, denylist, { reportStale = true, memo, onFileInspection } = {}) {
  const allowlist = parseAllowlist(list.find((file) => file.path === ALLOWLIST_PATH)?.content.toString("utf8") ?? "[]");
  // Raw file findings depend only on this file, the fixed scanner/denylist and
  // policy identity. Allowlist counts and stale entries are evaluated per tree.
  const policy = list.find((file) => file.path === ALLOWLIST_PATH)?.oid ?? "absent";
  const findings = list.flatMap(({ path, mode, oid, content }) => {
    const key = JSON.stringify([path, mode, oid, policy]);
    if (memo?.has(key)) return memo.get(key);
    onFileInspection?.(path);
    const findings = inspectPath(path, denylist);
    const label = safePath(path, denylist);
    if (!["100644", "100755"].includes(mode))
      findings.push({ path: label, category: "unsupported-git-entry" });
    if (!content.includes(0)) {
      try {
        new TextDecoder("utf-8", { fatal: true }).decode(content);
      } catch {
        findings.push({ path: label, category: "invalid-utf8" });
      }
      findings.push(
        ...inspectText(content.toString("utf8"), path, denylist, { detailed: true }),
      );
    }
    memo?.set(key, findings);
    return findings;
  });
  return reviewedFindings(allowlist, findings, { reportStale }).map((f) => ({ ...f, path: safePath(f.path, denylist) }));
}
// Exact reviewed exceptions for published commit messages. A commit cannot name its own
// SHA in its tree, so the checked-out policy applies; entries for unscanned commits wait.
export const COMMIT_ALLOWLIST_PATH = "scripts/publication-commit-allowlist.json";
function commitExceptions(root, commits) {
  const path = resolve(root, COMMIT_ALLOWLIST_PATH);
  const list = existsSync(path) ? parseAllowlist(readFileSync(path, "utf8")) : [];
  reviewedFindings(list, []);
  if (list.some((entry) => !/^commit\/[a-f0-9]{40}$/.test(entry.path) || !entry.lineSha256))
    throw new Error("publication-commit-allowlist-entry");
  const scanned = new Set(commits.map((commit) => `commit/${commit}`));
  return list.filter((entry) => scanned.has(entry.path));
}
export function inspectRepository(root, { staged = false, history = false, revisions = [], memoize = true, onFileInspection } = {}) {
  const denylist = loadDenylist(root);
  const findings = inspectFiles(files(root, { staged }), denylist);
  if (history) {
    const refs = revisions.length ? revisions : ["--all"];
    const commits = git(["rev-list", ...refs], root)
      .trim()
      .split("\n")
      .filter(Boolean);
    const messages = [];
    const memo = memoize ? new Map() : undefined;
    for (const commit of commits) {
      const fields = git(["show", "-s", "--format=%an%x00%ae%x00%cn%x00%ce%x00%P%x00%B", commit], root).split(
        "\0",
      );
      const [author, authorEmail, committer, committerEmail, parents, body] = fields;
      if (!publicIdentity(author, authorEmail) || !publicIdentity(committer, committerEmail))
        findings.push({ path: "commit", category: "private-commit-identity" });
      if (!subjectAccepted(body.split(/\r?\n/)[0], parents.trim().split(" ").filter(Boolean).length))
        findings.push({ path: "commit-message", category: "commit-subject" });
      messages.push(...inspectText(body, `commit/${commit}`, denylist, { detailed: true }));
      const list = files(root, { revision: commit });
      // Each historical tree applies its own policy; stale entries are reported for the current tree only.
      findings.push(...inspectFiles(list, denylist, { reportStale: false, memo, onFileInspection }));
    }
    for (const finding of reviewedFindings(commitExceptions(root, commits), messages))
      findings.push({ path: finding.path === ALLOWLIST_PATH ? COMMIT_ALLOWLIST_PATH : "commit-message", category: finding.category });
  }
  return findings;
}
if (main(import.meta.url))
  run(() => {
    const args = process.argv.slice(2);
    const at = args.indexOf("--text");
    const revisions = args.includes("--history") ? historyRevisions(process.cwd(), args) : [];
    if (at >= 0) finish(inspectText(readFileSync(args[at + 1], "utf8"), "text", loadDenylist(process.cwd())));
    else
      finish(
        inspectRepository(process.cwd(), {
          staged: args.includes("--staged"),
          history: args.includes("--history"),
          revisions,
        }),
      );
  });
