// Source: docklet-next/issues/820
// Revision: 3444f02a6740b1e22fc34f829032c9c7068d410e
// Retrieved: 2026-12-09
// License: Apache-2.0
// Deviations: Original FIFO, settlement, identity and bounded-memory regression tests.
import { act } from "react";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useQueryClient } from "@tanstack/react-query";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { registerIdentityLifetime } from "@/data/identity-lifetime";
import { setAppLocale } from "@/app/i18n/locale-store";
import { renderWithApp } from "@/test/render";
import { ImageDriftController, ImageDriftNotice, ImageDriftRows } from "./image-drift";
import { clearSentStackRequests, imageDriftIntents, rememberImageDriftIntent, pruneImageDriftIntents, rememberStackRequest, requestImageDriftConfirmation, sentStackRequest } from "./image-drift-request";
import { StackUpdatePanel } from "./update-panel";
afterEach(()=>{cleanup();clearSentStackRequests();imageDriftIntents.clear();setAppLocale("de");vi.restoreAllMocks();});
async function setup() {
 setAppLocale("en-US");const adapter=createDemoAdapter(), original=await adapter.getStack("media");
 const stack={...original,services:original.services.slice(0,1).map(s=>({...s,name:"service-"+"long".repeat(80),update:{state:"unchecked" as const,current:s.image,runningImageRefs:["example.com/app:2"],definitionImage:"example.com/app:1"}}))};
 let reset=()=>{};
 registerIdentityLifetime(adapter.subscribeChanges,{version:()=>0,active:()=>true,listen:cb=>{reset=cb;return ()=>{};}});
 const deploy=vi.spyOn(adapter,"runStackCommand").mockResolvedValue("sent");
 let publish=(rows:unknown[])=>{void rows;};
 function Publish(){const client=useQueryClient();publish=rows=>client.setQueryData(["actions"],rows);return null;}
 renderWithApp(<><ImageDriftController/><Publish/><ImageDriftNotice stack={stack}/><ImageDriftRows stack={stack}/><StackUpdatePanel services={stack.services}/><StackUpdatePanel services={stack.services.map(s=>({...s,update:{state:"unchecked" as const,current:s.image}}))}/></>,adapter);
 return {adapter,stack,deploy,reset:()=>act(reset),publish:(rows:unknown[])=>act(()=>publish(rows))};
}
it("queues confirmations FIFO and advances only after the first request settles; cancel sends nothing",async()=>{
 const {stack,deploy}=await setup();let settle!:()=>void;
 deploy.mockReturnValueOnce(new Promise<string>(resolve=>{settle=()=>resolve("first");}));
 act(()=>{requestImageDriftConfirmation({stack,command:"start"});requestImageDriftConfirmation({stack:{...stack,id:"second",services:stack.services.map(s=>({...s,name:"second-service"}))},command:"redeploy"});});
 expect((await screen.findByRole("alertdialog")).textContent).toContain(stack.services[0]!.name);
 fireEvent.click(screen.getByRole("button",{name:"Deploy with definition images"}));
 expect(screen.getByRole("alertdialog").textContent?.includes("second-service")).toBe(false);
 await act(async()=>settle());
 await waitFor(()=>expect(screen.getByRole("alertdialog").textContent).toContain("second-service"));
 fireEvent.click(screen.getByRole("button",{name:"Cancel"}));
 expect(deploy).toHaveBeenCalledTimes(1);expect(deploy.mock.calls[0]?.[0]).toBe(stack.id);
 expect(screen.queryByRole("alertdialog")===null).toBe(true);
});
it("identity change clears the queue, resend memory and unobserved intents",async()=>{
 const {stack,reset,deploy}=await setup();
 rememberStackRequest(stack.id,"start");rememberImageDriftIntent("unseen",{stack,command:"redeploy"});
 act(()=>{requestImageDriftConfirmation({stack,command:"start"});requestImageDriftConfirmation({stack:{...stack,id:"second"},command:"start"});});
 await screen.findByRole("alertdialog");reset();
 expect(screen.queryByRole("alertdialog")===null).toBe(true);expect(sentStackRequest(stack.id)).toBeUndefined();expect(imageDriftIntents.size).toBe(0);expect(deploy).not.toHaveBeenCalled();
});
it("a confirmation pending across an identity change does not swallow the next owner's cancellation",async()=>{
 const {stack,reset,deploy}=await setup();
 deploy.mockReturnValueOnce(new Promise<string>(()=>{}));
 act(()=>requestImageDriftConfirmation({stack,command:"start"}));
 await screen.findByRole("alertdialog");fireEvent.click(screen.getByRole("button",{name:"Deploy with definition images"}));
 reset();
 const cancelled=vi.fn();
 act(()=>requestImageDriftConfirmation({stack:{...stack,id:"bulk"},command:"redeploy",onAccepted:vi.fn(),onCancelled:cancelled}));
 await screen.findByRole("alertdialog");fireEvent.click(screen.getByRole("button",{name:"Cancel"}));
 await waitFor(()=>expect(cancelled).toHaveBeenCalledTimes(1));
});
it.each(["succeeded","cancelled","failed"])("settlement %s clears resend memory and intent",async status=>{
 const {stack,publish}=await setup();rememberStackRequest(stack.id,"start");rememberImageDriftIntent("run",{stack,command:"redeploy"});
 publish([{id:"run",status,stackId:stack.id,runtime:{currentIntent:true}}]);expect(sentStackRequest(stack.id)).toBeUndefined();expect(imageDriftIntents.has("run")).toBe(false);
});
it("drops observed intents when a run disappears and bounds unobserved intents by count and age",async()=>{
 const {stack,publish}=await setup();rememberImageDriftIntent("run",{stack,command:"redeploy"});publish([{id:"run",status:"running",stackId:stack.id}]);publish([]);expect(imageDriftIntents.size).toBe(0);
 for(let i=0;i<140;i++)rememberImageDriftIntent(String(i),{stack,command:"redeploy"});expect(imageDriftIntents.size).toBe(128);
 vi.spyOn(Date,"now").mockReturnValue(Date.now()+300_001);pruneImageDriftIntents();expect(imageDriftIntents.size).toBe(0);
});
it("bounds long service names in both drift and update rows and names services in the warning",async()=>{
 const {stack}=await setup();const names=screen.getAllByText(stack.services[0]!.name,{exact:true});expect(names.length).toBe(3);
 for(const name of names){expect(name.classList.contains("truncate")).toBe(true);expect(name.classList.contains("max-w-40")).toBe(true);}
 expect(screen.getByRole("alert").classList.contains("border-warning/40")).toBe(true);expect(screen.getByRole("alert").textContent).toContain(stack.services[0]!.name);
});
it("keeps failed receipt refreshes in FIFO order despite a slow first stack read",async()=>{
 const {adapter,stack,publish}=await setup();let release!:(value:typeof stack)=>void;
 vi.spyOn(adapter,"getStack").mockImplementationOnce(()=>new Promise(resolve=>{release=resolve;})).mockResolvedValue({...stack,id:"second",services:stack.services.map(s=>({...s,name:"second-service"}))});
 rememberStackRequest(stack.id,"start");rememberStackRequest("second","redeploy");
 publish([{id:"first-run",status:"failed",stackId:stack.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}},{id:"second-run",status:"failed",stackId:"second",lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}]);
 await waitFor(()=>expect(adapter.getStack).toHaveBeenCalledTimes(1));expect(screen.queryByRole("alertdialog")===null).toBe(true);
 await act(async()=>release(stack));expect((await screen.findByRole("alertdialog")).textContent).toContain(stack.services[0]!.name);
 fireEvent.click(screen.getByRole("button",{name:"Cancel"}));await waitFor(()=>expect(screen.getByRole("alertdialog").textContent).toContain("second-service"));
});

it("an old settled receipt does not erase a later request for the same stack",async()=>{
 const {stack,publish}=await setup();const settled={id:"old",status:"succeeded",stackId:stack.id,runtime:{currentIntent:true}};
 publish([settled]);rememberStackRequest(stack.id,"start",{pullPolicy:"never"});publish([settled]);
 expect(sentStackRequest(stack.id)?.command).toBe("start");
});
it("age pruning retains an observed running rebuild intent",async()=>{
 const {stack}=await setup();rememberImageDriftIntent("active",{stack,command:"redeploy",options:{pullPolicy:"build"}});
 vi.spyOn(Date,"now").mockReturnValue(Date.now()+300_001);pruneImageDriftIntents(new Map([["active","running"]]));expect(imageDriftIntents.has("active")).toBe(true);
});
it("identity change detaches a pending refresh and ignores its late result",async()=>{
 const {adapter,stack,publish,reset}=await setup();let release!:(value:typeof stack)=>void;
 vi.spyOn(adapter,"getStack").mockImplementationOnce(()=>new Promise(resolve=>{release=resolve;})).mockResolvedValue({...stack,services:stack.services.map(s=>({...s,name:"new-identity-service"}))});
 publish([{id:"old",status:"failed",stackId:stack.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}]);
 await waitFor(()=>expect(adapter.getStack).toHaveBeenCalledTimes(1));reset();
 publish([{id:"new",status:"failed",stackId:stack.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}]);
 expect((await screen.findByRole("alertdialog")).textContent).toContain("new-identity-service");
 await act(async()=>release(stack));expect(screen.getByRole("alertdialog").textContent?.includes(stack.services[0]!.name)).toBe(false);
 fireEvent.click(screen.getByRole("button",{name:"Cancel"}));expect(screen.queryByRole("alertdialog")===null).toBe(true);
});

it.each(["cancel", "confirm"])("replaces a queued stack intent and settles displaced bulk owners exactly once (%s)", async action => {
 const {stack,deploy}=await setup();
 const cancelled=vi.fn(), accepted=vi.fn(), latestCancelled=vi.fn(), latestAccepted=vi.fn();
 act(()=>{requestImageDriftConfirmation({stack,command:"start",onAccepted:accepted,onCancelled:cancelled});requestImageDriftConfirmation({stack,command:"redeploy",onAccepted:latestAccepted,onCancelled:latestCancelled});});
 await screen.findByRole("alertdialog");
 expect(cancelled).toHaveBeenCalledTimes(1);expect(accepted).not.toHaveBeenCalled();
 fireEvent.click(screen.getByRole("button",{name:action==="cancel"?"Cancel":"Deploy with definition images"}));
 await waitFor(()=>expect(screen.queryByRole("alertdialog")===null).toBe(true));
 expect(latestAccepted).toHaveBeenCalledTimes(action==="confirm"?1:0);
 expect(latestCancelled).toHaveBeenCalledTimes(action==="cancel"?1:0);
 expect(cancelled).toHaveBeenCalledTimes(1);expect(deploy).not.toHaveBeenCalled();
});

it("merges a refusal refresh with an already queued stack and cancels its displaced owner",async()=>{
 const {adapter,stack,publish}=await setup();
 vi.spyOn(adapter,"getStack").mockResolvedValue(stack);
 const cancelled=vi.fn();
 act(()=>requestImageDriftConfirmation({stack,command:"start",onCancelled:cancelled}));
 rememberStackRequest(stack.id,"redeploy");
 publish([{id:"refused",status:"failed",stackId:stack.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}]);
 await waitFor(()=>expect(cancelled).toHaveBeenCalledTimes(1));
 fireEvent.click(screen.getByRole("button",{name:"Cancel"}));
 await waitFor(()=>expect(screen.queryByRole("alertdialog")===null).toBe(true));
});
