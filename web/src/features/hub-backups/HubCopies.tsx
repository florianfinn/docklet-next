// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original view of the key and the unencrypted leftovers of Hub archives on backup targets.

import { useQueryClient } from "@tanstack/react-query";
import { KeyRound, Trash2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { useLocale, useTranslations } from "use-intl";

import { useBackupTargets } from "@/data/backup-queries";
import { useAdapter } from "@/data/use-adapter";
import { formatInstant } from "@/domain/format";
import type { HubBackupCopies } from "@/domain/hub-backup";
import { RecoveryKeyDialog } from "@/features/settings/backups/RecoveryKeyDialog";
import { Button } from "@/shared/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/shared/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/shared/ui/dialog";

type PlainCopy = HubBackupCopies["plain"][number];

export function HubCopies({ copies, queryKey, canShowKey, canManage, keyOpen, onKeyOpen, formatBytes, errorText }: {
  copies: HubBackupCopies;
  queryKey: readonly string[];
  canShowKey: boolean;
  canManage: boolean;
  keyOpen: boolean;
  onKeyOpen: (open: boolean) => void;
  formatBytes: (bytes: number, locale: string) => string;
  errorText: (error: unknown) => string;
}) {
  const t = useTranslations("hubBackups.copies");
  const locale = useLocale();
  const adapter = useAdapter();
  const client = useQueryClient();
  const targets = useBackupTargets(copies.plain.length > 0);
  const [remove, setRemove] = useState<PlainCopy | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const targetName = (id: string) => targets.data?.find((target) => target.id === id)?.name ?? id;
  const refresh = () => client.invalidateQueries({ queryKey: [...queryKey] });
  const closeRemove = () => { setRemove(null); setError(""); };
  async function removeCopy() {
    if (!remove) return;
    setBusy(true); setError("");
    try {
      await adapter.deletePlainHubCopy(remove.targetId, remove.backupId);
      closeRemove();
      toast.success(t("plainDeleted"));
    } catch (cause) { setError(errorText(cause)); }
    finally { setBusy(false); void refresh(); }
  }
  return <>
    {copies.key.configured && <Card className={copies.key.viewed ? "mb-5" : "mb-5 border-warning/50"}>
      <CardHeader><CardTitle className="flex items-center gap-2"><KeyRound className="size-4" />{t("keyTitle")}</CardTitle>
        <CardDescription role={copies.key.viewed ? undefined : "status"}>{t(copies.key.viewed ? "keySaved" : "keyUnsaved")}</CardDescription></CardHeader>
      <CardContent><Button variant={copies.key.viewed ? "outline" : "default"} disabled={!canShowKey} onClick={() => onKeyOpen(true)}>{t("showKey")}</Button></CardContent>
    </Card>}
    {copies.plain.length > 0 && <Card className="mb-5">
      <CardHeader><CardTitle>{t("plainTitle")}</CardTitle><CardDescription>{t("plainHint")}</CardDescription></CardHeader>
      <CardContent><ul className="divide-y">{copies.plain.map((copy) => <li key={`${copy.targetId}/${copy.backupId}`} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
        <span className="min-w-0"><span className="block font-mono text-xs break-all">{copy.backupId}</span>
          <span className="text-xs text-muted-foreground">{t("plainDetail", { target: targetName(copy.targetId), size: formatBytes(copy.size, locale), modified: formatInstant(copy.modifiedAt) })}</span></span>
        <Button size="sm" variant="outline" disabled={!canManage} aria-label={t("plainDeleteLabel", { name: copy.backupId })} onClick={() => setRemove(copy)}><Trash2 data-icon="inline-start" />{t("plainDelete")}</Button>
      </li>)}</ul></CardContent>
    </Card>}
    {keyOpen && <RecoveryKeyDialog id="hub-copy" name={t("keyName")} warning={t("keyWarning")} load={() => adapter.getHubCopyKey()} onClose={() => { onKeyOpen(false); void refresh(); }} />}
    <Dialog open={!!remove} onOpenChange={(open) => { if (!open && !busy) closeRemove(); }}>
      <DialogContent>
        <DialogHeader><DialogTitle>{t("plainDeleteTitle")}</DialogTitle><DialogDescription>{remove ? t("plainDeleteConsequences", { name: remove.backupId, target: targetName(remove.targetId) }) : ""}</DialogDescription></DialogHeader>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter><Button variant="outline" disabled={busy} onClick={closeRemove}>{t("cancel")}</Button><Button variant="destructive" disabled={busy} onClick={() => void removeCopy()}>{t("plainDelete")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  </>;
}
