import { createHash } from "node:crypto";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import test from "node:test";
import { assertNoDrift } from "../scripts/openapi-contract.mjs";
import { reasonLiterals } from "../scripts/reason-literals.mjs";
import { agentFixture } from "../scripts/agent-contract.mjs";

test("the v9 manifest records the merged activity discovery producer", () => {
  const spec = readFileSync(new URL("../api/openapi.json", import.meta.url));
  const fixture = readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json", import.meta.url));
  assert.deepEqual(agentFixture(spec, fixture), fixture);
  const changed = JSON.parse(spec);
  const recoveryName = JSON.parse(fixture).activityDiscovery.recovery.$ref.split("/").at(-1);
  const recovery = changed.components.schemas[recoveryName];
  delete recovery.properties.unknownReason;
  assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)), fixture), fixture);
  const manifest = JSON.parse(fixture);
  assert.ok(manifest.imageSafety.edgeCommands.includes("image.counts"));
  assert.ok(manifest.activityDiscovery.optionalFields.includes("stepTrace"));
  assert.ok(manifest.activityDiscovery.optionalFields.includes("recovery"));
});

test("the contract guard rejects a changed Huma operation", () => {
  const original = readFileSync(new URL("../api/openapi.json", import.meta.url));
  const types = readFileSync(new URL("../web/src/api/generated/schema.ts", import.meta.url));
  const changed = JSON.parse(original);
  changed.paths["/health"].get.operationId = "health-check-changed";
  const changedExport = Buffer.from(JSON.stringify(changed));

  assert.doesNotThrow(() => assertNoDrift(original, types, original, types));
  assert.throws(
    () => assertNoDrift(original, types, changedExport, types),
    /API contract drift: api\/openapi\.json/,
  );
  assert.throws(
    () => assertNoDrift(original, types, original, Buffer.from("changed generated types")),
    /API contract drift: web\/src\/api\/generated\/schema\.ts/,
  );
});

test("v7 lifecycle manifest changes with executable DTOs and admission operations", () => {
  const spec = readFileSync(new URL("../api/openapi.json", import.meta.url));
  const fixture = readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json", import.meta.url));
  const manifest = JSON.parse(fixture);
  assert.equal(manifest.imageLifecycle.routes.length, 10);
  assert.equal(manifest.imageLifecycle.edgeRoutes.length, 7);
  assert.equal(manifest.imageLifecycle.retiredRoutes.length, 2);
  for (const route of manifest.imageLifecycle.retiredRoutes) {
    const operation = JSON.parse(spec).paths[route.path][route.method.toLowerCase()];
    assert.equal(operation.deprecated, true);
    assert.ok(JSON.stringify(operation.responses["409"]).includes("ImageOperationError"));
  }
  assert.ok(manifest.lifecycleOperations.includes("update-project"));
  assert.ok(manifest.lifecycleOperations.includes("restore-project"));
  assert.ok(manifest.imageSafety.capabilities.includes("restore"));
  for (const path of ["/environments/{id}/updater/projects/{projectId}/update", "/environments/{id}/updater/{kind}/{targetId}/restore-points/{pointId}/restore"]) {
    assert.equal(JSON.parse(spec).paths[path].post.parameters.find((parameter) => parameter.name.toLowerCase() === "idempotency-key").required, true);
  }
  for (const suffix of ["LifecycleIntent", "LifecycleResult", "RestorePoint", "RuntimeOptions"]) {
    const changed = JSON.parse(spec);
    const producer = Object.keys(manifest.imageLifecycle.schemas).find((key) => key.endsWith(suffix));
    const schema = changed.components.schemas[producer];
    delete schema.properties[Object.keys(schema.properties)[0]];
    assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)), fixture), fixture);
  }
});

test("every lifecycle and policy producer reason is declared and translated", () => {
  const spec = JSON.parse(readFileSync(new URL("../api/openapi.json", import.meta.url)));
  const source = readFileSync(new URL("../types/image/reason.go", import.meta.url), "utf8");
  const declared = new Set(source.match(/const ReasonEnum = "([^"]+)"/)[1].split(","));
  for (const [name, fields] of Object.entries({
    SchedulerOutcome: ["code"], SchedulerTargetOutcome: ["code"],
    JobscheduleJobStatus: ["code"], UpdaterAutoUpdatePolicy: ["code", "applyCode", "bookkeepingCode"],
    UpdaterSystemImageHint: ["code"], ProjectUpdateInfo: ["policyCode"],
  })) {
    for (const field of fields) assert.deepEqual(new Set(spec.components.schemas[name].properties[field].enum), declared, `${name}.${field}`);
  }
  for (const code of spec.components.schemas.ImageProblem.properties.code.enum) assert.ok(declared.has(code), code);
  for (const locale of ["en", "de"]) {
    const catalogue = readFileSync(new URL(`../web/src/features/images/messages/errors-${locale}.ts`, import.meta.url), "utf8");
    for (const code of declared) assert.ok(catalogue.includes(`"${code.replaceAll(".", "_")}"`), `${locale}: missing reason ${code}`);
  }
  const directories = ["../backend/internal/project/", "../backend/internal/project/children/lifecycle/",
    "../backend/internal/updater/", "../backend/internal/job/", "../backend/internal/vulnerability/"];
  for (const directory of directories) {
    const recursive = directory.endsWith("updater/") || directory.endsWith("job/") || directory.endsWith("vulnerability/");
    for (const name of readdirSync(new URL(directory, import.meta.url), { recursive })) {
      if (!name.endsWith(".go") || name.endsWith("_test.go") ||
          (directory.endsWith("project/") && !name.startsWith("lifecycle_"))) continue;
      const source = readFileSync(new URL(directory + name, import.meta.url), "utf8");
      for (const code of reasonLiterals(source))
        assert.ok(declared.has(code), `${directory}${name}: undeclared reason ${code}`);
      const patterns = [ /"((?:image|registry|update|restore|runtime|run|job|vulnerability)\.[a-z_-]+)"/g,
        /\bCode\s*:\s*"([^"]+)"/g, /\b(?:code|Code)\s*:?=\s*"([^"]+)"/g,
        /(?:Failure|skip)\(\s*"([^"]+)"/g, /policyCode\([^,]+,\s*"([^"]+)"/g ];
      for (const pattern of patterns) for (const [, code] of source.matchAll(pattern))
        assert.ok(declared.has(code), `${directory}${name}: undeclared reason ${code}`);
    }
  }
});

test("v7 policy manifest binds hub schedules, frozen revisions and notification producers", () => {
  const spec = readFileSync(new URL("../api/openapi.json", import.meta.url));
  const fixture = readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json", import.meta.url));
  const manifest = JSON.parse(fixture);
  assert.equal(manifest.imagePolicies.owner, "hub");
  assert.equal(manifest.imagePolicies.defaultMode, "check");
  assert.deepEqual(manifest.imagePolicies.targetKinds, ["stack", "container"]);
  assert.equal(manifest.imagePolicies.routes.length, 5);
  const document = JSON.parse(spec);
  for (const schema of ["JobscheduleConfig", "JobscheduleUpdate"]) {
    assert.equal(document.components.schemas[schema].properties.pollingInterval, undefined);
    assert.equal(document.components.schemas[schema].properties.autoUpdateInterval, undefined);
  }
  for (const suffix of ["AutoUpdatePolicy", "UpdateWindow", "UpdateCandidate", "SystemImageHints", "ProjectUpdateInfo"]) {
    const changed = JSON.parse(spec);
    const name = Object.keys(manifest.imagePolicies.schemas).find((key) => key.endsWith(suffix));
    delete changed.components.schemas[name].properties[Object.keys(changed.components.schemas[name].properties)[0]];
    assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)), fixture), fixture);
  }
  assert.equal(manifest.imageSafety.inactiveCapabilities.includes("policies"), false);
  for (const [path, item] of Object.entries(document.paths)) {
    if (!path.includes("/updater/")) continue;
    const expected = [...path.matchAll(/\{([^}]+)\}/g)].map((match) => match[1]).sort();
    for (const operation of Object.values(item)) {
      if (!operation?.operationId) continue;
      const actual = (operation.parameters ?? []).filter((parameter) => parameter.in === "path").map((parameter) => parameter.name).sort();
      assert.deepEqual(actual, expected, operation.operationId);
    }
  }
});


test("reason helper guard catches unprefixed arguments and returns", () => {
  const source = `
    policyTarget(one.TargetID, st.Failed, "BOGUS")
    policyTargetWithActivity(one.TargetID, accepted.ID, st.Failed, "MISSING")
    policyTarget(one.TargetID, st.Failed, policyCode(errors.New("Human message"), "FALLBACK"))
    func policyCode(err error, fallback string) string {
      if status.GetStatus() == 403 { return "FORBIDDEN" }
      return fallback
    }
    func other() string { return "ordinary text" }
    // policyTarget(id, status, "comment")
  `;
  assert.deepEqual(reasonLiterals(source), ["BOGUS", "MISSING", "FALLBACK", "FORBIDDEN"]);
});


test("vulnerability producers and Edge routes change the v8 fingerprint", () => {
 const spec=readFileSync(new URL("../api/openapi.json",import.meta.url));
 const fixture=readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json",import.meta.url));
 const original=agentFixture(spec,fixture);
 const changed=JSON.parse(spec);
 const name=Object.keys(changed.components.schemas).find(name=>name.endsWith("ScanRun") && changed.components.schemas[name].properties.status);
 assert.ok(name);changed.components.schemas[name].properties.status.enum.push("invalid-state");
 assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)),fixture),original);
 const manifest=JSON.parse(original);
 assert.ok(manifest.vulnerability.routes.some(route=>route.path==="/environments/{id}/vulnerabilities/runs" && route.method==="GET"));
 const listChanged=JSON.parse(spec);
 delete listChanged.paths["/environments/{id}/vulnerabilities/runs"];
 assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(listChanged)),fixture),original);
 for(const command of ["vulnerability.scan","vulnerability.scan_host","vulnerability.run","vulnerability.runs","vulnerability.ignore.bulk","vulnerability.unignore.bulk"])
  assert.ok(manifest.vulnerability.edgeRoutes.some(route=>route.command===command),command);
});


test("vulnerability problem fields and shared routes are covered by the v8 fingerprint", () => {
 const spec=readFileSync(new URL("../api/openapi.json",import.meta.url));
 const fixture=readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json",import.meta.url));
 const original=agentFixture(spec,fixture);
 const manifest=JSON.parse(original);
 assert.ok(manifest.vulnerability.schemas.VulnerabilityProblem);
 for (const field of ["code", "activityId", "status"]) {
  const changed=JSON.parse(spec);
  changed.components.schemas.VulnerabilityProblem.properties[field].description="changed failure field";
  assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)),fixture),original,field);
 }
 const document=JSON.parse(spec);
 assert.equal(manifest.vulnerability.edgeRoutes.length, manifest.vulnerability.routes.length);
 for (const route of manifest.vulnerability.edgeRoutes) {
  assert.ok(document.paths[route.path.slice(4)]?.[route.method.toLowerCase()]?.tags.includes("Vulnerabilities"),route.path);
 }
});

function assertCodeEnums(spec) {
 const reasonSource=readFileSync(new URL("../types/image/reason.go",import.meta.url),"utf8");
 const declared=new Set(reasonSource.match(/const ReasonEnum = "([^"]+)"/)[1].split(","));
 for(const file of readdirSync(new URL("../types/activity/",import.meta.url))) {
  if(!file.endsWith(".go")||file.endsWith("_test.go"))continue;
  const source=readFileSync(new URL("../types/activity/"+file,import.meta.url),"utf8");
  for(const [,code] of source.matchAll(/\bCode\s*=\s*"([^"]+)"/g))declared.add(code);
 }
 let fields=0;
 for(const [name,schema] of Object.entries(spec.components.schemas)) {
  if(!/^(Activity|Updater)/.test(name))continue;
  for(const [field,shape] of Object.entries(schema.properties??{})) {
   if(!/(?:^code$|Code$)/.test(field))continue;
   fields++;
   assert.ok(Array.isArray(shape.enum)&&shape.enum.length>0,`${name}.${field}: undeclared code field`);
   for(const code of shape.enum)if(code!==null)assert.ok(declared.has(code),`${name}.${field}: undeclared reason ${code}`);
  }
 }
 assert.ok(fields>=15,"lifecycle and activity code surfaces were not scanned");
}

test("#254 every lifecycle and activity code field declares its vocabulary",()=>{
 const spec=JSON.parse(readFileSync(new URL("../api/openapi.json",import.meta.url)));
 assertCodeEnums(spec);
 const missing=structuredClone(spec);delete missing.components.schemas.UpdaterLifecycleResult.properties.pointCode.enum;
 assert.throws(()=>assertCodeEnums(missing),/UpdaterLifecycleResult.pointCode: undeclared code field/);
 const unknown=structuredClone(spec);unknown.components.schemas.ActivityRuntimeAdmission.properties.code.enum.push("synthetic.undeclared");
 assert.throws(()=>assertCodeEnums(unknown),/undeclared reason synthetic.undeclared/);
});

test("M24 nested recovery and manifest tuple schemas participate in v18", () => {
 const spec=JSON.parse(readFileSync(new URL("../api/openapi.json",import.meta.url)));
 const fixture=readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json",import.meta.url));
 const original=agentFixture(Buffer.from(JSON.stringify(spec)),fixture);
 const manifest=JSON.parse(original);
 for (const name of ["UpdaterRecoveryResult","UpdaterAppliedCandidate","UpdaterVerifiedImageRequest"]) {
  assert.ok(manifest.imageLifecycle.schemas[name],name);
  const changed=structuredClone(spec);changed.components.schemas[name].description="changed recovery contract";
  assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)),fixture),original,name);
 }
});


test("v20 peer confirmation fields participate in the agent fingerprint", () => {
 const spec=JSON.parse(readFileSync(new URL("../api/openapi.json",import.meta.url)));
 const fixture=readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json",import.meta.url));
 const original=agentFixture(Buffer.from(JSON.stringify(spec)),fixture);
 for(const [name,field] of [["ImageRuntimeIdentityBlocker","uncertainty"],["ActivityRuntimeTargetRequest","acknowledgedUncertainty"],["ActivityRuntimeOptions","acknowledgedUncertainty"],["ActivityRuntimeLifecycleAdmissionRequest","acknowledgedUncertainty"]]) {
  const changed=structuredClone(spec);delete changed.components.schemas[name].properties[field];
  assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)),fixture),original,`${name}.${field}`);
 }
});

test("#736 nested rebuild advice schemas participate in the v29 fingerprint", () => {
 const spec=JSON.parse(readFileSync(new URL("../api/openapi.json",import.meta.url)));
 const fixture=readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json",import.meta.url));
 const original=agentFixture(Buffer.from(JSON.stringify(spec)),fixture);
 assert.ok(JSON.parse(original).imageSafety.updateInfoGraph.ImageRebuildAdvice);
 for (const [name, field] of [["ImageRebuildAdvice","findingCount"],["ImageRebuildCompose","source"]]) {
  const changed=structuredClone(spec);
  changed.components.schemas[name].properties[field]={type:"string"};
  assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)),fixture),original,`${name}.${field}`);
 }
});

test("v30 control graph changes the manifest and v29 bytes stay frozen", () => {
 const spec = readFileSync(new URL("../api/openapi.json", import.meta.url));
 const fixture = readFileSync(new URL("../types/contract/testdata/agent-hub-v32.json", import.meta.url));
 const old = readFileSync(new URL("../types/contract/testdata/agent-hub-v29.json", import.meta.url));
 assert.equal(createHash("sha256").update(old).digest("hex"), "f692f04c2145211b520f46237539b8b6216de6c7cf2eae715be676924d5b3bcf");
 const changed = JSON.parse(spec);
 changed.components.schemas.ActivityRuntimeHealthSkip.properties.reason.enum.pop();
 assert.notDeepEqual(agentFixture(Buffer.from(JSON.stringify(changed)), fixture), fixture);
 assert.equal(JSON.parse(fixture).healthWaitControl.minimumContract, 30);
});
