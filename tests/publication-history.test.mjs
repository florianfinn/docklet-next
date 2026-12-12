import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve, dirname } from "node:path";
import { historyRevisions, isPublicationRule } from "../scripts/publication-history.mjs";
import { inspectRepository } from "../scripts/check-publication.mjs";
import { ALLOWLIST_PATH, lineHash } from "../scripts/publication-allowlist-core.mjs";
import { FIXTURES } from "../scripts/publication-fixtures.mjs";
import { scratch, stage, writeJSON, rawCommit, git, invoke, ok, ROOT } from "./helpers.mjs";

function event(root, name, data, command) {
  writeJSON(root, ".git/event.json", data);
  return historyRevisions(root, [], { GITHUB_EVENT_NAME: name, GITHUB_EVENT_PATH: resolve(root, ".git/event.json") }, command);
}
function pair(t) {
  const root = scratch(t);
  const base = rawCommit(root);
  stage(root, "sample.txt", "safe\n");
  const head = rawCommit(root);
  return { root, base, head };
}
test("PR events select only base..head and explicit CLI revisions win", (t) => {
  const { root, base, head } = pair(t);
  assert.deepEqual(event(root, "pull_request", { pull_request: { base: { sha: base }, head: { sha: head } } }), [`${base}..${head}`]);
  assert.deepEqual(historyRevisions(root, [head], { GITHUB_EVENT_NAME: "pull_request" }), [head]);
  assert.deepEqual(historyRevisions(root, [], {}), ["--all"]);
});
test("push events select only before..after", (t) => {
  const { root, base, head } = pair(t);
  assert.deepEqual(event(root, "push", { before: base, after: head }), [`${base}..${head}`]);
});
test("zero, missing, unavailable and non-ancestor push bases select full history", (t) => {
  const { root, base, head } = pair(t);
  for (const before of ["0".repeat(40), undefined, "f".repeat(40)])
    assert.deepEqual(event(root, "push", { before, after: head }), ["--all"]);
  assert.deepEqual(event(root, "push", { before: head, after: base }), ["--all"]);
});
test("invalid event SHAs throw", (t) => {
  const { root, base, head } = pair(t);
  for (const sha of [undefined, "HEAD", "f".repeat(39), "-".repeat(40)]) {
    assert.throws(() => event(root, "pull_request", { pull_request: { base: { sha }, head: { sha: head } } }));
    assert.throws(() => event(root, "pull_request", { pull_request: { base: { sha: base }, head: { sha } } }));
    assert.throws(() => event(root, "push", { before: base, after: sha }));
    if (sha !== undefined) assert.throws(() => event(root, "push", { before: sha, after: head }));
  }
});
test("rule changes select full revision list, including an intermediate reverted rule", (t) => {
  const { root, base, head } = pair(t);
  const pr = { pull_request: { base: { sha: base }, head: { sha: head } } };
  for (const path of ["scripts/check-publication.mjs", "scripts/repository.mjs", "scripts/commit-subject.mjs",
    "scripts/publication-patterns.mjs", ALLOWLIST_PATH, "scripts/publication-commit-allowlist.json"]) {
    assert.deepEqual(event(root, "pull_request", pr, () => path + "\0"), [head], path);
    assert.deepEqual(event(root, "push", { before: base, after: head }, (args) => args[0] === "log" ? path + "\0" : ""), ["--all"], path);
  }
  const original = readFileSync(resolve(root, ALLOWLIST_PATH), "utf8");
  stage(root, ALLOWLIST_PATH, original + "\n");
  rawCommit(root);
  stage(root, ALLOWLIST_PATH, original);
  const reverted = rawCommit(root);
  assert.deepEqual(event(root, "pull_request", { pull_request: { base: { sha: head }, head: { sha: reverted } } }), [reverted]);
});
test("publication rule set closes over all transitive local scanner imports", () => {
  const seen = new Set();
  function visit(path) {
    if (seen.has(path)) return;
    seen.add(path);
    assert.equal(isPublicationRule(path), true, path);
    const source = readFileSync(resolve(ROOT, path), "utf8");
    for (const [, dependency] of source.matchAll(/(?:from\s+|import\s*(?:\(\s*)?)['"]([^'"]+)['"]/g)) {
      if (dependency.startsWith("node:")) continue;
      assert.equal(dependency.startsWith("./"), true, dependency);
      visit(dirname(path) + "/" + dependency.slice(2));
    }
  }
  visit("scripts/check-publication.mjs");
});
test("memoized history equals uncached history across policy, path and removed private data changes", (t) => {
  const root = scratch(t);
  const value = FIXTURES["private-hostname"][0];
  stage(root, "sample.txt", value);
  const first = rawCommit(root);
  const policy = JSON.parse(readFileSync(resolve(root, ALLOWLIST_PATH), "utf8"));
  stage(root, ALLOWLIST_PATH, JSON.stringify([...policy, {
    path: "sample.txt", category: "private-hostname", lineSha256: lineHash(value),
    reason: "Synthetic exact exception for historical memo verification.",
  }]));
  rawCommit(root);
  stage(root, "other.txt", value);
  rawCommit(root);
  stage(root, "sample.txt", "safe\n");
  stage(root, "other.txt", "safe\n");
  stage(root, ALLOWLIST_PATH, JSON.stringify(policy));
  rawCommit(root);
  let cached = 0, uncached = 0;
  const findings = inspectRepository(root, { history: true, onFileInspection: () => cached++ });
  assert.deepEqual(findings, inspectRepository(root, { history: true, memoize: false, onFileInspection: () => uncached++ }));
  assert.ok(cached < uncached, "unchanged file inspections must be reused");
  assert.equal(findings.filter((f) => f.path === "sample.txt" && f.category === "private-hostname").length, 1);
  assert.equal(findings.filter((f) => f.path === "other.txt" && f.category === "private-hostname").length, 1);
  // Policy suppression happens per tree even when the file blob is unchanged.
  assert.equal(git(root, "rev-list", "--count", `${first}..HEAD`), "3");
});

test("renaming a publication rule away selects full history", (t) => {
  const root = scratch(t);
  const base = rawCommit(root);
  git(root, "mv", "scripts/publication-history.mjs", "scripts/history.mjs");
  const head = rawCommit(root);
  assert.deepEqual(event(root, "pull_request", { pull_request: { base: { sha: base }, head: { sha: head } } }), [head]);
  assert.deepEqual(event(root, "push", { before: base, after: head }), ["--all"]);
});
test("a merge importing a second-parent rule change selects full history", (t) => {
  const root = scratch(t);
  const ancestor = rawCommit(root);
  stage(root, "sample.txt", "safe\n");
  const firstParent = rawCommit(root);
  git(root, "reset", "--hard", ancestor);
  stage(root, "scripts/publication-history.mjs", readFileSync(resolve(root, "scripts/publication-history.mjs"), "utf8") + "\n");
  const secondParent = rawCommit(root);
  // The second parent's rule change is already reachable from the range base.
  // Only the merge's delta against its first parent exposes that rule path.
  stage(root, "sample.txt", "safe\n");
  const tree = git(root, "write-tree");
  const head = ok(invoke(root, "git", ["commit-tree", tree, "-p", firstParent, "-p", secondParent], { input: "test: merge history\n" }));
  git(root, "update-ref", "refs/heads/main", head);
  assert.deepEqual(event(root, "pull_request", { pull_request: { base: { sha: secondParent }, head: { sha: head } } }), [head]);
  assert.deepEqual(event(root, "push", { before: secondParent, after: head }), ["--all"]);
});
test("memoized history distinguishes the same blob with different Git modes", (t) => {
  const root = scratch(t);
  stage(root, "sample.txt", "safe-target");
  const regular = rawCommit(root);
  const blob = git(root, "rev-parse", regular + ":sample.txt");
  git(root, "update-index", "--cacheinfo", "120000", blob, "sample.txt");
  const link = rawCommit(root);
  assert.equal(git(root, "rev-parse", link + ":sample.txt"), blob);
  git(root, "update-index", "--cacheinfo", "100644", blob, "sample.txt");
  rawCommit(root);
  const cached = inspectRepository(root, { history: true });
  assert.deepEqual(cached, inspectRepository(root, { history: true, memoize: false }));
  assert.equal(cached.filter((f) => f.path === "sample.txt" && f.category === "unsupported-git-entry").length, 1);
});
