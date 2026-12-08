// Source: docklet-next/issues/816
// Revision: f2294256644f7b252ebcf342c70f2c43a66761d0
// Retrieved: 2026-12-08
// License: Apache-2.0
// Deviations: Original shared drift confirmation request shape.
import type {Stack} from "@/domain/model";
import type {StackCommand,StackDeployOptions} from "@/data/adapter";
export const driftServices = (stack: Pick<Stack,"services">) => stack.services.filter(service => service.update.runningImageRefs?.length).filter((service,index,rows) => rows.findIndex(row => row.name===service.name)===index);
export interface ImageDriftRequest { stack: Stack; command: StackCommand; options?: StackDeployOptions; onAccepted?: (options: StackDeployOptions) => unknown }
export function requestImageDriftConfirmation(request: ImageDriftRequest) { window.dispatchEvent(new CustomEvent("docklet:image-drift",{detail:request})); }

// Retain the requested deploy mode when a newly discovered drift refuses admission.
export const imageDriftIntents = new Map<string, ImageDriftRequest>();
