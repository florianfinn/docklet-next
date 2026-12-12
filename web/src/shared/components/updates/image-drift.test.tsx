// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original drift confirmation gesture and fresh-refusal coverage.

import { clearSentStackRequests, imageDriftIntents, rememberStackRequest, requestImageDriftConfirmation } from "./image-drift-request";
import {cleanup,fireEvent,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {createDemoAdapter} from "@/data/demo/demo-adapter";
import {renderStackDetail} from "@/data/message-code";
import {renderWithApp} from "@/test/render";
import {setAppLocale} from "@/app/i18n/locale-store";
import {ImageDriftController,ImageDriftNotice} from "./image-drift";
import {StackUpdatePanel} from "./update-panel";
afterEach(()=>{cleanup(); clearSentStackRequests(); imageDriftIntents.clear();setAppLocale("de");});
it.each(["en-US","de"] as const)("%s confirmation binds consent to the displayed references; cancel sends nothing",async locale=>{
 setAppLocale(locale);const adapter=createDemoAdapter();
 const original=renderStackDetail(await adapter.getStack("media"),locale);
 const stack={...original,services:original.services.slice(0,1).map(service=>({...service,update:{state:"unchecked" as const,current:service.image,runningImageRefs:["example.com/external:2"],definitionImage:"example.com/definition:1"}}))};
 const deploy=vi.spyOn(adapter,"runStackCommand").mockResolvedValue("run");
 renderWithApp(<><ImageDriftController/><ImageDriftNotice stack={stack}/><StackUpdatePanel services={stack.services}/></>,adapter);
 requestImageDriftConfirmation({stack,command:"redeploy"});
 const dialog=await screen.findByRole("alertdialog");expect(dialog.textContent).toContain(stack.services[0]!.name);expect(dialog.textContent).toContain("example.com/external:2");expect(dialog.textContent).toContain("example.com/definition:1");
 fireEvent.click(screen.getByRole("button",{name:locale==="de"?"Abbrechen":"Cancel"}));expect(deploy).not.toHaveBeenCalled();
 requestImageDriftConfirmation({stack,command:"start",options:{pullPolicy:"never"}});
 await screen.findByRole("alertdialog");fireEvent.click(screen.getByRole("button",{name:locale==="de"?"Mit Images aus der Definition deployen":"Deploy with definition images"}));
 await waitFor(()=>expect(deploy).toHaveBeenCalledExactlyOnceWith(stack.id,"start",{pullPolicy:"never",imageDriftAccepted:[{service:stack.services[0]!.name,runningImageRefs:["example.com/external:2"]}]}));
});

it.each(["en-US","de"] as const)("%s confirmation says when the definition image may be built (#855)",async locale=>{
 setAppLocale(locale);const adapter=createDemoAdapter();
 const original=renderStackDetail(await adapter.getStack("media"),locale);
 const drifted=(build:boolean)=>({...original,services:original.services.slice(0,1).map(service=>({...service,update:{state:"unchecked" as const,current:service.image,runningImageRefs:["example.com/external:2"],definitionImage:"app:latest",...(build?{definitionImageBuild:true}:{})}}))});
 const hint=locale==="de"?"Der Deploy baut es dann womöglich aus dem Quellcode":"The deploy may build it from source";
 renderWithApp(<ImageDriftController/>,adapter);
 requestImageDriftConfirmation({stack:drifted(false),command:"redeploy"});
 expect((await screen.findByRole("alertdialog")).textContent?.includes(hint)).toBe(false);
 fireEvent.click(screen.getByRole("button",{name:locale==="de"?"Abbrechen":"Cancel"}));
 await waitFor(()=>expect(screen.queryByRole("alertdialog")).toBeNull());
 requestImageDriftConfirmation({stack:drifted(true),command:"redeploy"});
 expect((await screen.findByRole("alertdialog")).textContent?.includes(hint)).toBe(true);
});
it("refreshes the stack after a failed drift receipt and confirms fresh refs with the sent command",async()=>{
 setAppLocale("en-US");const adapter=createDemoAdapter();
 const original=await adapter.getStack("media");
 const fresh={...original,services:original.services.slice(0,1).map(service=>({...service,update:{state:"unchecked" as const,current:service.image,runningImageRefs:["example.com/fresh:3"],definitionImage:"example.com/definition:1"}}))};
 vi.spyOn(adapter,"getStack").mockResolvedValue(fresh);
 const deploy=vi.spyOn(adapter,"runStackCommand").mockResolvedValue("new-run");
 const {useQueryClient}=await import("@tanstack/react-query");
 function Publish(){const client=useQueryClient();return <button onClick={()=>client.setQueryData(["actions"],[{id:"failed-run",status:"failed",stackId:fresh.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}])}>Publish refusal</button>;}
 rememberStackRequest(fresh.id,"start",{pullPolicy:"never"});
 renderWithApp(<><ImageDriftController/><Publish/></>,adapter);
 fireEvent.click(screen.getByRole("button",{name:"Publish refusal"}));
 expect((await screen.findByRole("alertdialog")).textContent).toContain("example.com/fresh:3");
 fireEvent.click(screen.getByRole("button",{name:"Deploy with definition images"}));
 await waitFor(()=>expect(deploy).toHaveBeenCalledWith(fresh.id,"start",{pullPolicy:"never",imageDriftAccepted:[{service:fresh.services[0]!.name,runningImageRefs:["example.com/fresh:3"]}]}));
});

it("a refused run this browser did not send offers only the remedy",async()=>{
 setAppLocale("en-US");const adapter=createDemoAdapter();
 const original=await adapter.getStack("media");
 const fresh={...original,id:"unsent-stack",services:original.services.slice(0,1).map(service=>({...service,update:{state:"unchecked" as const,current:service.image,runningImageRefs:["example.com/fresh:3"],definitionImage:"example.com/definition:1"}}))};
 vi.spyOn(adapter,"getStack").mockResolvedValue(fresh);
 const deploy=vi.spyOn(adapter,"runStackCommand").mockResolvedValue("new-run");
 const {useQueryClient}=await import("@tanstack/react-query");
 function Publish(){const client=useQueryClient();return <button onClick={()=>client.setQueryData(["actions"],[{id:"failed-run",status:"failed",stackId:fresh.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}])}>Publish refusal</button>;}
 renderWithApp(<><ImageDriftController/><Publish/></>,adapter);
 fireEvent.click(screen.getByRole("button",{name:"Publish refusal"}));
 expect((await screen.findByRole("alertdialog")).textContent).toContain("example.com/fresh:3");
 expect(screen.queryByRole("button",{name:"Deploy with definition images"})===null).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:"Cancel"}));expect(deploy).not.toHaveBeenCalled();
});

it.each(["en-US","de"] as const)("%s truncated drift offers only the remedy and sends no acceptance",async locale=>{
 setAppLocale(locale);const adapter=createDemoAdapter();const original=renderStackDetail(await adapter.getStack("media"),locale);
 const stack={...original,services:original.services.slice(0,1).map(service=>({...service,update:{state:"unchecked" as const,current:service.image,runningImageRefs:["example.com/app:1","example.com/app:2","example.com/app:3","example.com/app:4"],runningImageRefsTruncated:true,definitionImage:"example.com/definition:1"}}))};
 const deploy=vi.spyOn(adapter,"runStackCommand").mockResolvedValue("run");renderWithApp(<ImageDriftController/>,adapter);
 requestImageDriftConfirmation({stack,command:"redeploy"});
 const dialog=await screen.findByRole("alertdialog");expect(dialog.textContent).toContain(locale==="de"?"mehr als vier":"More than four");
 expect(screen.queryByRole("button",{name:locale==="de"?"Mit Images aus der Definition deployen":"Deploy with definition images"})===null).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:locale==="de"?"Abbrechen":"Cancel"}));expect(deploy).not.toHaveBeenCalled();
});

it("retains rebuild intent when new drift is discovered during execution", async () => {
 setAppLocale("en-US");const adapter=createDemoAdapter(), original=await adapter.getStack("media");
 const fresh={...original,services:original.services.slice(0,1).map(service=>({...service,update:{state:"unchecked" as const,current:service.image,runningImageRefs:["example.com/fresh:3"],definitionImage:"example.com/definition:1"}}))};
 vi.spyOn(adapter,"getStack").mockResolvedValue(fresh);
 const accepted=vi.fn(), deploy=vi.spyOn(adapter,"runStackCommand");
 rememberStackRequest(fresh.id,"start",{pullPolicy:"never"});
 imageDriftIntents.set("rebuild-run",{stack:original,command:"redeploy",options:{pullPolicy:"build"},onAccepted:accepted});
 const {useQueryClient}=await import("@tanstack/react-query");
 function Publish(){const client=useQueryClient();return <button onClick={()=>client.setQueryData(["actions"],[{id:"rebuild-run",status:"failed",stackId:fresh.id,lifecycleCode:"compose.image-drift",runtime:{currentIntent:true}}])}>Publish rebuild refusal</button>;}
 renderWithApp(<><ImageDriftController/><Publish/></>,adapter);
 fireEvent.click(screen.getByRole("button",{name:"Publish rebuild refusal"}));await screen.findByRole("alertdialog");
 fireEvent.click(screen.getByRole("button",{name:"Deploy with definition images"}));
 expect(accepted).toHaveBeenCalledExactlyOnceWith({pullPolicy:"build",imageDriftAccepted:[{service:fresh.services[0]!.name,runningImageRefs:["example.com/fresh:3"]}]});
 expect(deploy).not.toHaveBeenCalled();expect(imageDriftIntents.has("rebuild-run")).toBe(false);
});
