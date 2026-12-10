// Source: docklet-next/issues/820
// Revision: 3444f02a6740b1e22fc34f829032c9c7068d410e
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original rebuild placement gestures, mapped host identity and command-path coverage.
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { useStacks } from "@/data/queries";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { renderRun, renderStackDetail } from "@/data/message-code";
import { setAppLocale } from "@/app/i18n/locale-store";
import { renderWithApp } from "@/test/render";
import { StackHeader } from "@/features/stacks/detail/StackHeader";
import { useStackMenu } from "@/features/stacks/overview/stack-menu";
import { ActionsMenu } from "@/shared/components/action-menu";
import { RunBusyError } from "@/data/run-gate";
import { presentationStore, resetActionIdentity } from "@/features/activity/run-presentation";
import { RunErrorBox } from "@/features/activity/RunFocus";
import { RebuildDeployController } from "./rebuild-deploy";
import { RebuildAdviceDetails } from "./rebuild-advice-details";
import { ImageDriftController } from "./image-drift";
import { BindingRefusal } from "./binding-refusal";
import { StackUpdateDialog } from "./stack-update-dialog";
import { StackBindingNotice } from "./stack-binding-notice";
import { clearSentStackRequests, imageDriftIntents } from "./image-drift-request";
import { UpdatePanel } from "./update-panel";
import { advice, build } from "@/data/http/rebuild-advice.test-support";
import { activity } from "@/data/http/activity-reader.test-support";
import { mapActivitySummary } from "@/data/http/map-dto";
import type { StackDetail } from "@/domain/model";
const label="Rebuild and deploy";
afterEach(()=>{cleanup();setAppLocale("de");clearSentStackRequests();imageDriftIntents.clear();resetActionIdentity();});
async function fixture(){
 setAppLocale("en-US");const adapter=createDemoAdapter();
 const stack={...renderStackDetail(await adapter.getStack("media"),"en-US"),hasBuildDirective:true,composeName:build.project,path:"/mapped/example",hostId:"0"};
 vi.spyOn(adapter,"getStack").mockResolvedValue({...stack,deployments:[]});vi.spyOn(adapter,"listStacks").mockResolvedValue([stack]);
 const deploy=vi.spyOn(adapter,"runStackCommand").mockResolvedValue("rebuilt");
 return {adapter,stack,deploy};
}
function StackRead(){const query=useStacks();return <output data-testid="stacks-read">{query.isSuccess?"ready":"loading"}</output>;}
function Controllers(){return <><RebuildDeployController/><ImageDriftController/></>;}
async function confirm(){await screen.findByRole("alertdialog");fireEvent.click(screen.getAllByRole("button",{name:label}).at(-1)!);}
it("header rebuild uses the command path, binds inline progress and does not ask for drift twice",async()=>{
 const {adapter,stack,deploy}=await fixture();
 const drift={...stack,services:stack.services.map(s=>({...s,update:{state:"unchecked" as const,current:s.image,runningImageRefs:["example.com/app:2"]}}))};
 vi.spyOn(adapter,"getStack").mockResolvedValue({...drift,deployments:[]});
 renderWithApp(<><StackHeader stack={drift as StackDetail} host={undefined} inline/><Controllers/></>,adapter);
 const menu=await screen.findByRole("button",{name:"More deploy options"});menu.focus();await userEvent.keyboard("{Enter}");
 fireEvent.click(await screen.findByRole("menuitem",{name:label}));
 fireEvent.click(await screen.findByRole("button",{name:"Deploy with definition images"}));await confirm();
 await waitFor(()=>expect(deploy).toHaveBeenCalledTimes(1));
 expect(deploy.mock.calls[0]?.[2]?.pullPolicy).toBe("build");expect(deploy.mock.calls[0]?.[2]?.imageDriftAccepted?.length).toBe(stack.services.length);
 await waitFor(()=>expect(presentationStore.get().byRun.rebuilt).toBe("inline"));
 expect(screen.queryByRole("alertdialog")===null).toBe(true);
});
it("header rebuild is blocked while another command runs",async()=>{
 const {adapter,stack,deploy}=await fixture();
 renderWithApp(<><StackHeader stack={{...stack,busyActionId:"busy"}} host={undefined}/><Controllers/></>,adapter);
 expect((screen.getByRole("button",{name:"More deploy options"}) as HTMLButtonElement).disabled).toBe(true);expect(deploy).not.toHaveBeenCalled();
});
it("header dropdown carries the capability reason",async()=>{
 const {adapter,stack}=await fixture();const capability=adapter.getCapability.bind(adapter);
 vi.spyOn(adapter,"getCapability").mockImplementation(async(op,resource)=>({...await capability(op,resource),...(op==="redeployStack"?{available:false,disabledReasonCode:"capability.unavailable"}:{})}));
 renderWithApp(<StackHeader stack={stack} host={undefined}/>,adapter);
 const menu=await screen.findByRole("button",{name:"More deploy options"});menu.focus();await userEvent.keyboard("{Enter}");
 const item=await screen.findByRole("menuitem",{name:label});await waitFor(()=>expect(!!item.getAttribute("title")).toBe(true));expect(item.getAttribute("aria-disabled")).toBe("true");
});
it.each(["row","binding","notice","update-dialog","update-panel","advice"])("%s placement confirms and sends rebuild",async placement=>{
 const {adapter,stack,deploy}=await fixture();
 if(placement==="notice" || placement==="update-dialog") vi.spyOn(adapter,"getCapability").mockImplementation(async(operationId,resourceRef)=>({operationId,resourceRef:resourceRef!,available:true}));
 function Row(){const groups=useStackMenu(stack,false);return <ActionsMenu groups={groups} label="Stack actions"/>;}
 adapter.getUpdateEligibility=async()=>({services:[{service:stack.services[0]!.name,eligible:false,binding:{reason:"build-service",scope:"service",service:stack.services[0]!.name}}]});
 const content=placement==="row"?<Row/>:placement==="binding"?<BindingRefusal binding={{reason:"build-service",scope:"service",service:"api"}} stack={stack}/>:placement==="notice"?<StackBindingNotice stackId="0~media"/>:placement==="update-dialog"?<StackUpdateDialog stackId="0~media" onClose={()=>{}}/>:placement==="advice"?<RebuildAdviceDetails hostId="0" advice={{...advice,compose:build}}/>:<UpdatePanel hostId="0" update={{state:"local",current:stack.services[0]!.image,rebuildAdvice:{...advice,compose:build}}}/>;
 renderWithApp(<>{content}<Controllers/></>,["notice","update-dialog"].includes(placement)?{...adapter,kind:"http"}:adapter);
 if(placement==="row"){const trigger=await screen.findByRole("button",{name:"Stack actions"});trigger.focus();await userEvent.keyboard("{Enter}");fireEvent.click(await screen.findByRole("menuitem",{name:label}));}
 else {const button=await screen.findByRole("button",{name:label});await waitFor(()=>expect((button as HTMLButtonElement).disabled).toBe(false));fireEvent.click(button);}
 await confirm();await waitFor(()=>expect(deploy).toHaveBeenCalledExactlyOnceWith(stack.id,"redeploy",{pullPolicy:"build"}));
});
it.each([0,2])("advice hides an absent or ambiguous managed identity (%i)",async count=>{
 const {adapter,stack}=await fixture();vi.spyOn(adapter,"listStacks").mockResolvedValue(Array.from({length:count},(_,i)=>({...stack,id:String(i)})));
 renderWithApp(<><RebuildAdviceDetails hostId="0" advice={{...advice,compose:build}}/><StackRead/></>,adapter);
 await waitFor(()=>expect(screen.getByTestId("stacks-read").textContent).toBe("ready"));expect(screen.queryByRole("button",{name:label})===null).toBe(true);
});
it("advice selects only the matching Compose name and host despite mapped paths",async()=>{
 const {adapter,stack,deploy}=await fixture();vi.spyOn(adapter,"listStacks").mockResolvedValue([stack,{...stack,id:"other",hostId:"other-host"}]);
 renderWithApp(<><RebuildAdviceDetails hostId="0" advice={{...advice,compose:build}}/><StackRead/><Controllers/></>,adapter);
 await waitFor(()=>expect(screen.getByTestId("stacks-read").textContent).toBe("ready"));
 expect(screen.queryByRole("button",{name:label})!==null).toBe(true);fireEvent.click(screen.getByRole("button",{name:label}));await confirm();await waitFor(()=>expect(deploy).toHaveBeenCalledWith(stack.id,"redeploy",{pullPolicy:"build"}));
});
it.each(["en-US","de"] as const)("%s failed rebuild receipt renders catalogue text",async locale=>{
 const {adapter}=await fixture();setAppLocale(locale);
 const raw=mapActivitySummary({...activity("rebuild"),status:"failed",error:"refused",imageLifecycle:{runId:"rebuild",verified:false,volumeDataIncluded:false,code:"deploy.rebuild-unsupported-agent"}});
 const run=renderRun(raw,locale);renderWithApp(<RunErrorBox run={run}/>,adapter);
 expect(screen.getByText(locale==="de"?"Der Agent dieses Hosts ist zu alt, um Stacks neu zu bauen. Aktualisiere den Agent und versuche es erneut.":"This host's agent is too old to rebuild stacks. Update the agent and try again.")!==null).toBe(true);
});

it("header rebuild handles a command-gate refusal through the redeploy guard",async()=>{
 const {adapter,stack,deploy}=await fixture();deploy.mockRejectedValue(new RunBusyError("other-run"));
 renderWithApp(<><StackHeader stack={stack} host={undefined}/><Controllers/></>,adapter);
 const trigger=screen.getByRole("button",{name:"More deploy options"});trigger.focus();await userEvent.keyboard("{Enter}");
 fireEvent.click(await screen.findByRole("menuitem",{name:label}));await confirm();
 await waitFor(()=>expect(screen.queryByRole("alertdialog")===null).toBe(true));expect(deploy).toHaveBeenCalledTimes(1);
});
