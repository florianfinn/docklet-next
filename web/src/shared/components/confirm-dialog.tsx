import { Loader2Icon } from "lucide-react";
import { useRef, useState, type MouseEvent, type ReactNode, type RefObject } from "react";
import { useTranslations } from "use-intl";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/shared/ui/alert-dialog";
import { DialogError } from "./dialog-command";
import { useDialogCommand } from "./use-dialog-command";
import { buttonVariants } from "@/shared/ui/button";
import { cn } from "@/shared/lib/utils";

interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: ReactNode;
  confirmLabel: string;
  /**
   * A synchronous confirm closes the dialog at once. A returned promise keeps
   * it open and busy until it settles: `false` or a rejection keep it open
   * with an error so the user can retry or cancel; any other value closes it.
   */
  onConfirm: () => unknown;
  /** Report long-running results after navigation or an external target change. */
  onDetached?: (result: unknown) => void;
  formatError?: (error: unknown) => string;
  destructive?: boolean;
  confirmDisabled?: boolean;
  contentClassName?: string;
  /** Opener outside a Radix trigger (controlled use): focus returns to it on close unless another dialog took over. */
  returnFocus?: RefObject<HTMLElement | null>;
  children?: ReactNode;
}

const isPromise = (v: unknown): v is Promise<unknown> => !!v && typeof (v as Promise<unknown>).then === "function";

/** Confirmation for destructive or draft-discarding actions; Escape and Cancel keep everything. */
export function ConfirmDialog({ open, onOpenChange, title, description, confirmLabel, onConfirm, onDetached, formatError, destructive, confirmDisabled, children, contentClassName, returnFocus }: ConfirmDialogProps) {
  const t = useTranslations("common.actions");
  const feedback = useDialogCommand(open, title, formatError);
  const [pending, setPending] = useState(false);
  const inFlight = useRef(false);

  const change = (next: boolean) => {
    if (inFlight.current) return;
    feedback.clear();
    feedback.change(next, onOpenChange);
  };

  const confirm = (e: MouseEvent<HTMLButtonElement>) => {
    if (inFlight.current || confirmDisabled) {
      e.preventDefault();
      return;
    }
    const result = feedback.run(onConfirm, onDetached);
    const current = feedback.checkpoint();
    if (!isPromise(result)) { if (feedback.failed()) e.preventDefault(); return; }
    e.preventDefault();
    inFlight.current = true;
    setPending(true);
    result
      .then(
        (value) => {
          if (!current()) return;
          if (value === false && !feedback.failed()) feedback.reject(t("confirmFailed"));
          if (!feedback.failed()) {
            inFlight.current = false;
            feedback.change(false, onOpenChange);
          }
        },
      )
      .finally(() => {
        inFlight.current = false;
        setPending(false);
      });
  };

  return (
    <AlertDialog open={open} onOpenChange={change}>
      <AlertDialogContent {...feedback.bindings} className={cn("max-h-[calc(100dvh-2rem)] overflow-y-auto", contentClassName)} onEscapeKeyDown={(e) => inFlight.current && e.preventDefault()} aria-busy={pending || undefined}
        onCloseAutoFocus={returnFocus && ((e) => {
          e.preventDefault();
          if (!document.querySelector('[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]')) returnFocus.current?.focus();
        })}>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription asChild>
            <div className="text-sm text-muted-foreground">{description}</div>
          </AlertDialogDescription>
        </AlertDialogHeader>
        {children}
        <DialogError feedback={feedback} />
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>{t("cancel")}</AlertDialogCancel>
          <AlertDialogAction
            disabled={confirmDisabled}
            className={cn(destructive && buttonVariants({ variant: "destructive" }), "aria-busy:cursor-progress aria-busy:opacity-80")}
            onClick={confirm}
            aria-busy={pending || undefined}
            aria-disabled={pending || undefined}
            data-busy={pending || undefined}
          >
            {pending && <Loader2Icon data-icon="inline-start" className="animate-spin motion-reduce:animate-none" aria-hidden />}
            {confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
