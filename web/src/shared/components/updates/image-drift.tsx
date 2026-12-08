// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original reference-bound drift warning and confirmation.

import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslations } from "use-intl";
import type { Stack } from "@/domain/model";
import type { CodedActionRun } from "@/data/message-code";
import { driftServices, imageDriftIntents, sentStackRequest, type ImageDriftRequest } from "./image-drift-request";
import { useAdapter } from "@/data/use-adapter";
import { queryKeys } from "@/data/query-keys";
import { identityLifetime } from "@/data/identity-lifetime";
import { AlertDialog, AlertDialogContent, AlertDialogHeader, AlertDialogTitle, AlertDialogDescription, AlertDialogFooter, AlertDialogCancel } from "@/shared/ui/alert-dialog";
import { ConfirmDialog } from "@/shared/components/confirm-dialog";
import { Alert, AlertDescription } from "@/shared/ui/alert";

export function ImageDriftNotice({ stack }: { stack: Stack }) {
 const t=useTranslations("stacks.imageDrift");
 return driftServices(stack).length ? <Alert><AlertDescription>{t("title")}. {t("remedy")}</AlertDescription></Alert> : null;
}
export function ImageDriftController() {
 const adapter=useAdapter(), client=useQueryClient(), t=useTranslations("stacks.imageDrift"), common=useTranslations("common.actions");
 const [request,setRequest]=useState<ImageDriftRequest>();
 const seen=useRef(new Map<string,string>());
 useEffect(()=> {
  const receive=(event:Event)=>setRequest((event as CustomEvent<ImageDriftRequest>).detail);
  window.addEventListener("docklet:image-drift",receive);
  let current=true, epoch=0;
  const offIdentity=identityLifetime(adapter).listen(()=>{ epoch++; setRequest(undefined); seen.current.clear(); imageDriftIntents.clear(); });
  const off=client.getQueryCache().subscribe(event=> {
   if (event.query.queryKey[0]!=="actions") return;
   const runs=event.query.state.data as (CodedActionRun & {runtime?:{currentIntent?:boolean}})[] | undefined;
   for (const run of Array.isArray(runs)?runs:[]) {
    if (run.status === "succeeded" || run.status === "cancelled" || (run.status === "failed" && run.lifecycleCode !== "compose.image-drift")) imageDriftIntents.delete(run.id);
    const prior=seen.current.get(run.id); seen.current.set(run.id,run.status);
    if (run.status!=="failed" || run.lifecycleCode!=="compose.image-drift" || !run.stackId || prior==="failed" || (!run.runtime?.currentIntent && prior!=="running" && prior!=="queued")) continue;
    const intent=imageDriftIntents.get(run.id); imageDriftIntents.delete(run.id);
    const observed=epoch;
    void adapter.getStack(run.stackId).then(stack=>{if(!current || observed!==epoch)return;client.setQueryData(queryKeys.stack(stack.id),stack);if(!driftServices(stack).length)return;const sent=sentStackRequest(stack.id);setRequest(intent?{...intent,stack}:sent?{stack,...sent}:{stack,command:"redeploy",remedyOnly:true});}).catch(()=>undefined);
   }
  });
  return ()=>{current=false;off();offIdentity();window.removeEventListener("docklet:image-drift",receive);};
 },[adapter,client]);
 if (!request) return null;
 const services=driftServices(request.stack);
 const rows=<ul className="space-y-3">{services.map(service=><li key={service.name}><strong>{service.name}</strong><p className="break-all">{t("running")}: {service.update.runningImageRefs!.join(", ")}{service.update.runningImageRefsTruncated && " …"}</p><p className="break-all">{t("definition")}: {service.update.definitionImage}</p></li>)}</ul>;
 // A refusal whose request this browser did not send cannot be confirmed safely: remedy only.
 if(request.remedyOnly || services.some(service=>service.update.runningImageRefsTruncated)) return <AlertDialog open onOpenChange={open=>{if(!open)setRequest(undefined);}}><AlertDialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto"><AlertDialogHeader><AlertDialogTitle>{t("title")}</AlertDialogTitle><AlertDialogDescription asChild><div>{!request.remedyOnly && <p>{t("truncated")}</p>}<p>{t("remedy")}</p></div></AlertDialogDescription></AlertDialogHeader>{rows}<AlertDialogFooter><AlertDialogCancel>{common("cancel")}</AlertDialogCancel></AlertDialogFooter></AlertDialogContent></AlertDialog>;
 return <ConfirmDialog open onOpenChange={open=>{if(!open)setRequest(undefined);}} title={t("title")} description={t("remedy")} confirmLabel={t("confirm")} onConfirm={()=>{ const options={...request.options,imageDriftAccepted:services.map(service=>({service:service.name,runningImageRefs:service.update.runningImageRefs!}))}; return request.onAccepted ? request.onAccepted(options) : adapter.runStackCommand(request.stack.id,request.command,options); }}>
 {rows}
 </ConfirmDialog>;
}

export function ImageDriftRows({stack}:{stack:Stack}) {
 const t=useTranslations("stacks.imageDrift");
 return <ul>{driftServices(stack).map(service=><li key={service.name} className="flex min-w-0 gap-2"><span className="min-w-24 shrink-0 font-medium">{service.name}</span><span className="min-w-0 truncate">{t("title")}: {service.update.runningImageRefs!.join(", ")}</span></li>)}</ul>;
}
