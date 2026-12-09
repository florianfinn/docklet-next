// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original deploy-option admission bounds coverage.
import {expect,it} from "vitest";
import {validStackDeployOptions} from "./runtime-commands";
it("accepts bounded reference consent and only known deploy policies",()=>{
 for(const pullPolicy of [undefined,"never","build"] as const) expect(validStackDeployOptions({pullPolicy,imageDriftAccepted:[{service:"app",runningImageRefs:["example.com/app:2"]}]})).toBe(true);
 for(const value of [null, [], {imageDriftAccepted:[null]},{pullPolicy:"always"},{other:true},{imageDriftAccepted:Array.from({length:33},()=>({service:"app",runningImageRefs:["example.com/app:2"]}))},{imageDriftAccepted:[{service:"",runningImageRefs:[]}]},{imageDriftAccepted:[{service:"app",runningImageRefs:["1","2","3","4","5"]}]}]) expect(validStackDeployOptions(value as never)).toBe(false);
});
