// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original reference-bound drift warning and confirmation. M64 #533: drift-unavailable confirmation and full-set digests for truncated rows.

import { TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslations } from "use-intl";
import type { DriftUnavailable, Stack } from "@/domain/model";
import type { CodedActionRun } from "@/data/message-code";
import { clearSentStackRequests, pruneImageDriftIntents, driftServices, imageDriftIntents, needsDriftConfirmation, sentStackRequest, type ImageDriftRequest } from "./image-drift-request";
import { DRIFT_UNAVAILABLE_REASON_KEYS } from "@/data/wire-catalogue-update";
import { useAdapter } from "@/data/use-adapter";
import { queryKeys } from "@/data/query-keys";
import { identityLifetime } from "@/data/identity-lifetime";
import { AlertDialog, AlertDialogContent, AlertDialogHeader, AlertDialogTitle, AlertDialogDescription, AlertDialogFooter, AlertDialogCancel } from "@/shared/ui/alert-dialog";
import { ConfirmDialog } from "@/shared/components/confirm-dialog";
import { Alert, AlertDescription } from "@/shared/ui/alert";

export function ImageDriftNotice({ stack }: { stack: Stack }) {
 const t=useTranslations("stacks.imageDrift");
 return driftServices(stack).length ? <Alert className="border-warning/40 bg-warning/8"><TriangleAlert className="text-warning" /><AlertDescription>{t("title")}: {driftServices(stack).map(service=>service.name).join(", ")}. {t("remedy")}</AlertDescription></Alert> : null;
}
// Both deploy refusal codes open this controller; the stack read says which consent is needed.
const DRIFT_CODES = ["compose.image-drift", "compose.drift-unavailable"];
export function DriftUnavailableText({ value }: { value: DriftUnavailable }) {
 const all=useTranslations();
 return <p role="status">{value.reason==="compose-file" && !value.file ? all("common.stackUpdates.driftUnavailable.compose-file-unnamed") : all(DRIFT_UNAVAILABLE_REASON_KEYS[value.reason],{file:value.file ?? ""})}</p>;
}
export function ImageDriftController() {
 const adapter=useAdapter(), client=useQueryClient(), t=useTranslations("stacks.imageDrift"), unavailableText=useTranslations("common.stackUpdates.driftUnavailable"), common=useTranslations("common.actions");
 const [requests,setRequests]=useState<ImageDriftRequest[]>([]);
 const queueRef=useRef<ImageDriftRequest[]>([]);
 const request=requests[0];
 // The request the user confirmed; closing any other request reports its cancellation to the owner (bulk result).
 const confirmed=useRef<ImageDriftRequest|undefined>(undefined);
 const advance=()=>{ if(request && confirmed.current!==request) request.onCancelled?.(); confirmed.current=undefined; queueRef.current=queueRef.current.filter(row=>row!==request); setRequests(queueRef.current); };
 // Latest intent owns one dialog per stack; displaced owners receive exactly one cancellation.
 const enqueue=useCallback((next:ImageDriftRequest)=>{
  const queue=queueRef.current, index=queue.findIndex(row=>row.stack.id===next.stack.id);
  if(index<0) queueRef.current=[...queue,next];
  else {
   const previous=queue[index]!;
   if(previous===confirmed.current) { next.onCancelled?.(); return; }
   previous.onCancelled?.();
   queueRef.current=queue.map((row,i)=>i===index?next:row);
  }
  setRequests(queueRef.current);
 },[]);
 const seen=useRef(new Map<string,string>());
 useEffect(()=> {
  const receive=(event:Event)=>enqueue((event as CustomEvent<ImageDriftRequest>).detail);
  window.addEventListener("docklet:image-drift",receive);
  let current=true, epoch=0;
  let refresh=Promise.resolve();
  const offIdentity=identityLifetime(adapter).listen(()=>{ epoch++; refresh=Promise.resolve(); queueRef.current=[]; setRequests([]); seen.current.clear(); imageDriftIntents.clear(); clearSentStackRequests(); });
  const timer=window.setInterval(()=>pruneImageDriftIntents(seen.current),30_000);
  const off=client.getQueryCache().subscribe(event=> {
   if (event.query.queryKey[0]!=="actions") return;
   const runs=event.query.state.data as (CodedActionRun & {runtime?:{currentIntent?:boolean}})[] | undefined;
   if (!Array.isArray(runs)) return;
   for (const id of seen.current.keys()) if (!runs.some(run=>run.id===id)) { imageDriftIntents.delete(id); seen.current.delete(id); }
   for (const run of runs) {
    if (run.status === "succeeded" || run.status === "cancelled" || (run.status === "failed" && !DRIFT_CODES.includes(run.lifecycleCode ?? ""))) imageDriftIntents.delete(run.id);
    const sent=run.stackId?sentStackRequest(run.stackId):undefined;
    const prior=seen.current.get(run.id);
    if (run.stackId && prior!==run.status && !["running","queued"].includes(run.status) && (run.runtime?.currentIntent || prior==="running" || prior==="queued")) clearSentStackRequests(run.stackId);
    seen.current.set(run.id,run.status);
    if (run.status!=="failed" || !DRIFT_CODES.includes(run.lifecycleCode ?? "") || !run.stackId || prior==="failed" || (!run.runtime?.currentIntent && prior!=="running" && prior!=="queued")) continue;
    const intent=imageDriftIntents.get(run.id); imageDriftIntents.delete(run.id);
    const observed=epoch;
    const stackId=run.stackId;
    refresh=refresh.then(()=>adapter.getStack(stackId)).then(stack=>{if(!current || observed!==epoch)return;client.setQueryData(queryKeys.stack(stack.id),stack);if(!needsDriftConfirmation(stack))return;enqueue(intent?{...intent,stack}:sent?{stack,...sent}:{stack,command:"redeploy",remedyOnly:true});}).catch(()=>undefined);
   }
  });
  return ()=>{current=false;window.clearInterval(timer);off();offIdentity();window.removeEventListener("docklet:image-drift",receive);};
 },[adapter,client,enqueue]);
 if (!request) return null;
 const services=driftServices(request.stack), unavailable=request.stack.driftUnavailable;
 const rows=services.length>0 && <ul className="space-y-3">{services.map(service=><li key={service.name}><strong>{service.name}</strong><p className="break-all">{t("running")}: {service.update.runningImageRefs!.join(", ")}{service.update.runningImageRefsTruncated && " …"}</p><p className="break-all">{t("definition")}: {service.update.definitionImage}</p>{service.update.definitionBuildHint && <p className="font-medium">{t("definitionBuild")}</p>}</li>)}</ul>;
 const title=services.length ? t("title") : unavailableText("title");
 // A refusal whose request this browser did not send cannot be confirmed safely: remedy only. A truncated
 // row is confirmable only with the producer's full-set digest (older agents send none).
 if(request.remedyOnly || services.some(service=>service.update.runningImageRefsTruncated && !service.update.runningImageRefsDigest)) return <AlertDialog open onOpenChange={open=>{if(!open)advance();}}><AlertDialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto"><AlertDialogHeader><AlertDialogTitle>{title}</AlertDialogTitle><AlertDialogDescription asChild><div>{!request.remedyOnly && <p>{t("truncated")}</p>}{unavailable && <DriftUnavailableText value={unavailable} />}{services.length>0 && <p>{t("remedy")}</p>}</div></AlertDialogDescription></AlertDialogHeader>{rows}<AlertDialogFooter><AlertDialogCancel>{common("cancel")}</AlertDialogCancel></AlertDialogFooter></AlertDialogContent></AlertDialog>;
 return <ConfirmDialog key={request.stack.id} open onOpenChange={open=>{if(!open)advance();}} title={title} description={<>{unavailable && <DriftUnavailableText value={unavailable} />}{services.length>0 && t("remedy")}</>} confirmLabel={services.length ? t("confirm") : unavailableText("confirm")} onConfirm={()=>{
  confirmed.current=request;
  const options={...request.options,
   ...(services.length ? {imageDriftAccepted:services.map(service=>({service:service.name,runningImageRefs:service.update.runningImageRefs!,...(service.update.runningImageRefsDigest ? {runningImageRefsDigest:service.update.runningImageRefsDigest} : {})}))} : {}),
   ...(unavailable ? {driftUnavailableAccepted:unavailable.digest} : {})};
  return request.onAccepted ? request.onAccepted(options) : adapter.runStackCommand(request.stack.id,request.command,options);
 }}>
 {rows}
 </ConfirmDialog>;
}

export function ImageDriftRows({stack}:{stack:Stack}) {
 const t=useTranslations("stacks.imageDrift");
 return <ul>{driftServices(stack).map(service=><li key={service.name} className="flex min-w-0 gap-2"><span className="min-w-24 max-w-40 truncate shrink-0 font-medium">{service.name}</span><span className="min-w-0 truncate">{t("title")}: {service.update.runningImageRefs!.join(", ")}</span></li>)}</ul>;
}
