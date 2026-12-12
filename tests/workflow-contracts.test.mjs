import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { assertWorkflow } from "./workflow-contracts.mjs";

function gateAllows(workflow, job, statuses) {
  const body = workflow.split(`  ${job}:\n`)[1]?.split(/^  [a-z][a-z-]*:\n/m)[0];
  const script = body?.match(/^        run: \|\n((?:          .*\n)+)/m)?.[1];
  assert.ok(script, `${job} gate script`);
  const [prerequisites, cases] = script.split('case "$SCOPE" in\n');
  const branch = cases?.match(new RegExp(`^            ${statuses.SCOPE}\\) (.+) ;;$`, "m"))?.[1];
  if (!branch) return false;
  const predicates = [...(prerequisites + branch).matchAll(/test "\$([A-Z_]+)" = (success|skipped)/g)];
  assert.ok(predicates.length, `${job} gate predicates`);
  return predicates.every(([, variable, expected]) => statuses[variable] === expected);
}

test("CI gates require the applicable results for full and text scopes", () => {
  const workflow = readFileSync(new URL("../.github/workflows/checks.yml", import.meta.url), "utf8");
  assertWorkflow("checks", workflow);
  for (const [label, statuses, verifyAllowed, checksAllowed] of [
    ["full success", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "success", VERIFY_RESULT: "success", IMAGE_RESULT: "success" }, true, true],
    ["text success", { SCOPE: "text", SCOPE_RESULT: "success", FULL_RESULT: "skipped", VERIFY_RESULT: "success", IMAGE_RESULT: "skipped" }, true, true],
    ["failed scope", { SCOPE: "full", SCOPE_RESULT: "failure", FULL_RESULT: "skipped", VERIFY_RESULT: "failure", IMAGE_RESULT: "skipped" }, false, false],
    // verify runs parallel to the full checks, so only the checks gate sees their result.
    ["failed matrix", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "failure", VERIFY_RESULT: "success", IMAGE_RESULT: "success" }, true, false],
    ["cancelled matrix", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "cancelled", VERIFY_RESULT: "success", IMAGE_RESULT: "success" }, true, false],
    ["skipped matrix", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "skipped", VERIFY_RESULT: "success", IMAGE_RESULT: "success" }, true, false],
    ["failed image", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "success", VERIFY_RESULT: "success", IMAGE_RESULT: "failure" }, true, false],
    ["skipped verify", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "success", VERIFY_RESULT: "skipped", IMAGE_RESULT: "success" }, true, false],
    ["failed verify", { SCOPE: "full", SCOPE_RESULT: "success", FULL_RESULT: "success", VERIFY_RESULT: "failure", IMAGE_RESULT: "success" }, true, false],
    ["unexpected full check in text scope", { SCOPE: "text", SCOPE_RESULT: "success", FULL_RESULT: "success", VERIFY_RESULT: "success", IMAGE_RESULT: "skipped" }, true, false],
    ["unexpected image in text scope", { SCOPE: "text", SCOPE_RESULT: "success", FULL_RESULT: "skipped", VERIFY_RESULT: "success", IMAGE_RESULT: "success" }, true, false],
  ]) {
    assert.equal(gateAllows(workflow, "verify", statuses), verifyAllowed, `${label}: verify`);
    assert.equal(gateAllows(workflow, "checks", statuses), checksAllowed, `${label}: checks`);
  }
});

for (const file of ["checks", "pr-text", "review-status"]) {
  const original = readFileSync(new URL(`../.github/workflows/${file}.yml`, import.meta.url), "utf8");
  test(`workflow contract ${file} accepts the tracked workflow`, () => assertWorkflow(file, original));
  const mutations = [
    ["timeout removed", (text) => text.replace("    timeout-minutes: 15\n", "")],
    ["timeout raised", (text) => text.replace("timeout-minutes: 15", "timeout-minutes: 150")],
    ["job key", (text) => text.replace(/^  (?:checks|pr-text|review):$/m, "  renamed:")],
    ["job name", (text) => text.replace(/^    name: .+$/m, "    name: renamed")],
    ["contents write", (text) => text.replace("contents: read", "contents: write")],
    ["extra permissions", (text) => text.replace("contents: read", "contents: read\n  actions: write")],
    ["job permissions", (text) => text.replace("    steps:", "    permissions: write-all\n    steps:")],
    ["floating action", (text) => text.replace(/checkout@[a-f0-9]{40}/, "checkout@v4")],
    ["missing action", (text) => text.replace(/^      - uses: actions\/setup-node.*\n/m, "")],
    ["cache", (text) => text.replace("actions/checkout@", "actions/cache@")],
    ["secret", (text) => text + "      - run: echo ${{ secrets.EXAMPLE }}\n"],
    [
      "checkout credentials",
      (text) => text.replace("persist-credentials: false", "persist-credentials: true"),
    ],
    ["main trigger", (text) => text.replace("branches: [main", "branches: [other")],
  ];
  for (const property of [
    "comment.body",
    "pull_request.title",
    "pull_request.body",
    "pull_request.head.ref",
  ]) {
    for (const multiline of [false, true]) {
      mutations.push([
        `shell interpolation ${property} ${multiline}`,
        (text) =>
          text +
          (multiline ? "      - run: |\n          echo " : "      - run: echo ") +
          "${{ github.event." +
          property +
          " }}\n",
      ]);
    }
  }
  if (file === "review-status") {
    mutations.push(
      ["review trigger", (text) => text.replace("pull_request_target:", "pull_request:")],
      [
        "checkout PR base",
        (text) =>
          text.replace("github.event.repository.default_branch", "github.event.pull_request.base.ref"),
      ],
      [
        "checkout PR head",
        (text) =>
          text.replace("github.event.repository.default_branch", "github.event.pull_request.head.ref"),
      ],
      [
        "owner gate",
        (text) => text.replace("author_association == 'OWNER'", "author_association != 'OWNER'"),
      ],
      ["review execution", (text) => text.replace("run: node scripts/review-status.mjs", "run: true")],
      ["PR permission", (text) => text.replace("pull-requests: read", "pull-requests: write")],
      ["status permission", (text) => text.replace("statuses: write", "statuses: read")],
    );
  } else {
    mutations.push(["PR trigger", (text) => text.replace("pull_request:", "pull_request_target:")]);
  }
  if (file === "checks") {
    mutations.push(
      ["missing lint stage", (text) => text.replace("[lint, test, build]", "[test, build]")],
      ["missing test stage", (text) => text.replace("[lint, test, build]", "[lint, build]")],
      ["missing build stage", (text) => text.replace("[lint, test, build]", "[lint, test]")],
      ["full stage timeout removed", (text) => text.replace("    timeout-minutes: ${{ matrix.stage == 'test' && 40 || 25 }}\n", "")],
      ["full stage timeout raised", (text) => text.replace("timeout-minutes: ${{ matrix.stage == 'test' && 40 || 25 }}", "timeout-minutes: ${{ matrix.stage == 'test' && 45 || 25 }}")],
      ["matrix stage command omitted", (text) => text.replace("run: pnpm run ${{ matrix.stage }}", "run: pnpm run lint")],
      ["matrix skipped for full scope", (text) => text.replace("if: needs.scope.outputs.value == 'full'", "if: needs.scope.outputs.value == 'text'")],
      ["verify skipped after scope failure", (text) => text.replace("    if: always()", "    if: success()")],
      ["checks skipped after verify failure", (text) => text.replace(/(  checks:[\s\S]*?)    if: always\(\)/, "$1    if: success()")],
      ["verify accepts failed scope", (text) => text.replace('test "$SCOPE_RESULT" = success', 'test "$SCOPE_RESULT" != cancelled')],
      ["checks accepts failed full stage", (text) => text.replace('full) test "$FULL_RESULT" = success &&', 'full) test "$FULL_RESULT" != cancelled &&')],
      ["checks accepts failed image stage", (text) => text.replace('test "$IMAGE_RESULT" = success', 'test "$IMAGE_RESULT" != cancelled')],
      ["checks accepts skipped verify", (text) => text.replace('test "$VERIFY_RESULT" = success', 'test "$VERIFY_RESULT" != cancelled')],
      ["checks accepts image on text scope", (text) => text.replace('test "$IMAGE_RESULT" = skipped', 'test "$IMAGE_RESULT" != cancelled')],
      ["verify waits for the full stage", (text) => text.replace("    needs: [scope]\n    if: always()", "    needs: [scope, full-checks]\n    if: always()")],
      ["feature push runs restored", (text) => text.replace("    branches: [main]\n", '    branches: [main, "feature/**"]\n')],
      ["PR synchronize trigger removed", (text) => text.replace("types: [opened, synchronize, reopened]", "types: [opened, reopened]")],
      ["main push trigger replaced", (text) => text.replace("  push:\n    branches: [main]\n", "  workflow_dispatch:\n    branches: [main]\n")],
      ["verify result not bound", (text) => text.replace("VERIFY_RESULT: ${{ needs.verify.result }}", "VERIFY_RESULT: success")],
      ["full result not bound in checks", (text) => text.replace(/(  checks:[\s\S]*?)FULL_RESULT: \$\{\{ needs\.full-checks\.result \}\}/, "$1FULL_RESULT: success")],
      ["full stage omitted from checks needs", (text) => text.replace("needs: [scope, verify, full-checks, package-image]", "needs: [scope, verify, package-image]")],
      ["Docker isolation removed", (text) => text.replace("sudo systemctl stop docker.service docker.socket containerd.service", "true")],
      ["Docker socket check removed", (text) => text.replace("test ! -S /run/docker.sock", "true")],
      ["text frozen install removed", (text) => text.replace("pnpm --dir web install --frozen-lockfile", "pnpm --dir web install")],
      ["full frozen install removed", (text) => {
        const at = text.lastIndexOf("pnpm --dir web install --frozen-lockfile");
        return text.slice(0, at) + "pnpm --dir web install" + text.slice(at + "pnpm --dir web install --frozen-lockfile".length);
      }],
      ["text Go pin removed", (text) => text.replace("go-version-file: backend/go.mod", "go-version: stable")],
      ["text install after the text tests", (text) => {
        const install = "      - if: needs.scope.outputs.value == 'text'\n        name: Install frozen web dependencies\n        run: pnpm --dir web install --frozen-lockfile\n";
        const tests = "        run: node scripts/change-scope.mjs --run-text-tests\n";
        return text.replace(install, "").replace(tests, tests + install);
      }],
      ["text Go step gated on the full scope", (text) => text.replace("# v7.0.0\n        if: needs.scope.outputs.value == 'text'", "# v7.0.0\n        if: needs.scope.outputs.value == 'full'")],
      ["base SHA removed", (text) => text.replace("PR_BASE_SHA: ${{ github.event.pull_request.base.sha }}", "PR_BASE_SHA: ''")],
      ["feature merge base removed", (text) => text.replace("base=$(git merge-base origin/main HEAD)", "base=")],
      ["base not exported", (text) => text.replace('echo "CHECK_BASE_SHA=$base" >> "$GITHUB_ENV"', "true")],
      ["constant concurrency group", (text) => text.replace(/  group: checks-.*\n/, "  group: checks-all\n")],
      ["shared main group", (text) => text.replace("github.ref == 'refs/heads/main' && github.run_id || ", "")],
      ["main runs cancelled", (text) => text.replace("cancel-in-progress: ${{ github.ref != 'refs/heads/main' }}", "cancel-in-progress: true")],
      ["continue on error", (text) => text.replace("    strategy:", "    continue-on-error: true\n    strategy:")],
      ["verify checkout depth removed", (text) => text.replace(/(  verify:[\s\S]*?)          fetch-depth: 0\n/, "$1")],
      ["publication history removed", (text) => text.replace("node scripts/check-publication.mjs --history", "true")],
      ["reduced text checks removed", (text) => text.replace("node scripts/change-scope.mjs --run-text-tests", "true")],
    );
  }
  for (const [label, mutate] of mutations) {
    test(`workflow contract ${file} rejects ${label}`, () => {
      const changed = mutate(original);
      assert.notEqual(changed, original);
      assert.throws(() => assertWorkflow(file, changed));
    });
  }
}
