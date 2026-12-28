// Source: docklet-next/docs/design/hub-backup.md
// Revision: 8f8c8f89bc6ebb7261862d0c35a6ddbc1513e9fa
// Retrieved: 2026-10-16
// License: Apache-2.0
// Deviations: Original Hub backup page for issue #32, using free UI primitives; M16 archive copy target, copy state and manual policy run (#286). M19: total contract-code catalogue maps.

import { formatInstant } from "@/domain/format";
import { MAINTENANCE_PHASE_KEYS, HUB_BACKUP_STATUS_KEYS } from "@/data/wire-catalogue-states";
import { scopedKey } from "@/data/wire-catalogue";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Archive, Download, HardDrive, RotateCw, Trash2, Upload } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";
import { useLocale, useTranslations } from "use-intl";

import { useAdapter } from "@/data/use-adapter";
import { useBackupTargets } from "@/data/backup-queries";
import { backupCodeKey } from "@/data/backup-error";
import { AdapterOutcomeError } from "@/data/capability";
import { hubBackupErrorCode, MAX_ENCRYPTED_HUB_BACKUP_BYTES, MAX_HUB_BACKUP_BYTES, type HubBackupPolicy, type HubBackupRun } from "@/domain/hub-backup";
import { EmptyState, PageHeader, QueryError } from "@/shared/components/page";
import { ToneBadge } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/shared/ui/card";
import { Checkbox } from "@/shared/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/shared/ui/dialog";
import { Input } from "@/shared/ui/input";
import { Label } from "@/shared/ui/label";
import { Progress } from "@/shared/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/shared/ui/select";
import { Skeleton } from "@/shared/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/shared/ui/table";

import { HubCopies } from "./HubCopies";
import { useHubBackupAccess } from "./use-backup-access";
import { formatSimpleBackupSchedule, parseSimpleBackupSchedule, validBackupTime, type BackupFrequency, type BackupWeekday } from "./simple-schedule";
import { useMaintenance } from "@/data/use-maintenance";

const keys = { runs: ["hub-backup-runs"], policy: ["hub-backup-policy"], storage: ["hub-backup-storage"], maintenance: ["hub-backup-maintenance"], copies: ["hub-backup-copies"] } as const;

function formatBytes(bytes: number, locale: string): string {
  if (!Number.isFinite(bytes)) return "–";
  const unit = bytes >= 1024 ** 3 ? "GB" : bytes >= 1024 ** 2 ? "MB" : "KB";
  const divisor = unit === "GB" ? 1024 ** 3 : unit === "MB" ? 1024 ** 2 : 1024;
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(bytes / divisor)} ${unit}`;
}

function useBackupErrorText() {
  const t = useTranslations("hubBackups");
  return (error: unknown) => {
    const code = hubBackupErrorCode(error);
    if (code === "backup.storage_unavailable") return t("storageUnavailable");
    if (code === "backup.tools_unavailable") return t("toolsUnavailable");
    if (code === "backup.size_limit") return t("errors.size");
    if (code === "backup.unsupported_media_type") return t("errors.type");
    if (code === "backup.maintenance") return t("errors.maintenance");
    if (code === "backup.recovery_required") return t("errors.recoveryRequired");
    if (code === "backup.not_found") return t("errors.notFound");
    if (code === "backup.timeout") return t("errors.timeout");
    if (code === "backup.invalid_policy") return t("errors.invalidPolicy");
    if (code === "backup.archive_key_required") return t("errors.keyRequired");
    if (code === "backup.archive_key_invalid") return t("errors.keyInvalid");
    if (code === "backup.copy.mount-failed" || code === "backup.copy.write-failed") return t("errors.target");
    if (["backup.invalid_archive", "backup.incompatible_server", "backup.incompatible_migration"].includes(code)) return t("errors.invalid");
    if (code === "run.busy" || code === "run.cancelling") return t("errors.busy");
    return t("errors.generic");
  };
}

function PolicyEditor({ policy, disabled, creating, onSave, onRun }: { policy: HubBackupPolicy; disabled: boolean; creating: boolean; onSave: (policy: HubBackupPolicy) => Promise<void>; onRun: (policyId: string) => void }) {
  const t = useTranslations("hubBackups");
  const initial = parseSimpleBackupSchedule(policy.schedule);
  const [frequency, setFrequency] = useState<BackupFrequency | "custom">(initial ? policy.enabled ? initial.frequency : "off" : "custom");
  const [time, setTime] = useState(initial?.time ?? "03:00");
  const [weekday, setWeekday] = useState<BackupWeekday>(initial?.frequency === "weekly" ? initial.weekday : "1");
  const [retentionCount, setRetentionCount] = useState(String(policy.retentionCount));
  const [copyTarget, setCopyTarget] = useState(policy.targetId ?? "none");
  // The hub reaches SMB and NFS shares and targets on its own host (0); other hosts' directories are out of reach.
  const targets = useBackupTargets(!disabled);
  const reachable = (targets.data ?? []).filter((target) => !target.retiredAt && (target.kind === "smb" || target.kind === "nfs" || target.hostId === "0"));
  const [busy, setBusy] = useState(false);
  const [invalid, setInvalid] = useState(false);
  async function save() {
    const count = Number(retentionCount);
    if (!Number.isSafeInteger(count) || count < 1 || (frequency !== "off" && frequency !== "custom" && !validBackupTime(time))) { setInvalid(true); return; }
    const schedule = frequency === "off" || frequency === "custom" ? policy.schedule : formatSimpleBackupSchedule(frequency === "weekly" ? { frequency, time, weekday } : { frequency, time });
    setInvalid(false); setBusy(true);
    try { await onSave({ ...policy, enabled: frequency === "custom" ? policy.enabled : frequency !== "off", schedule, retentionCount: count, targetId: copyTarget === "none" ? undefined : copyTarget }); }
    finally { setBusy(false); }
  }
  return (
    <Card>
      <CardHeader><CardTitle>{t("policy")}</CardTitle><CardDescription>{t("policyHint")}</CardDescription></CardHeader>
      <CardContent className="grid gap-4 sm:grid-cols-2">
        {frequency === "custom" ? <div className="grid gap-2 sm:col-span-2">
          <p className="text-sm font-medium">{t("customSchedule")}</p>
          <code className="rounded-md border bg-muted px-3 py-2 text-sm">{policy.schedule}</code>
          <p className="text-xs text-muted-foreground">{t("customScheduleHint")}</p>
          <Button type="button" variant="outline" className="w-fit" disabled={disabled || busy} onClick={() => setFrequency("daily")}>{t("replaceSchedule")}</Button>
        </div> : <>
          <div className="grid gap-1.5"><Label htmlFor={`frequency-${policy.id}`}>{t("frequency")}</Label>
            <Select value={frequency} onValueChange={(value) => setFrequency(value as BackupFrequency)} disabled={disabled || busy}>
              <SelectTrigger id={`frequency-${policy.id}`} className="w-full"><SelectValue /></SelectTrigger>
              <SelectContent><SelectItem value="off">{t("frequencyValues.off")}</SelectItem><SelectItem value="daily">{t("frequencyValues.daily")}</SelectItem><SelectItem value="weekly">{t("frequencyValues.weekly")}</SelectItem></SelectContent>
            </Select>
          </div>
          {frequency !== "off" && <>
            {frequency === "weekly" && <div className="grid gap-1.5"><Label htmlFor={`weekday-${policy.id}`}>{t("weekday")}</Label>
              <Select value={weekday} onValueChange={(value) => setWeekday(value as BackupWeekday)} disabled={disabled || busy}>
                <SelectTrigger id={`weekday-${policy.id}`} className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>{(["0", "1", "2", "3", "4", "5", "6"] as const).map((day) => <SelectItem key={day} value={day}>{t(`weekdays.${day}`)}</SelectItem>)}</SelectContent>
              </Select>
            </div>}
            <div className="grid gap-1.5"><Label htmlFor={`time-${policy.id}`}>{t("time")}</Label><Input id={`time-${policy.id}`} type="time" step={60} value={time} onChange={(event) => setTime(event.target.value)} disabled={disabled || busy} /><p className="text-xs text-muted-foreground">{t("timeHint")}</p></div>
          </>}
        </>}
        <div className="grid gap-1.5"><Label htmlFor={`keep-${policy.id}`}>{t("keepCount")}</Label><Input id={`keep-${policy.id}`} type="number" min={1} step={1} value={retentionCount} onChange={(event) => setRetentionCount(event.target.value)} disabled={disabled || busy} /></div>
        <div className="grid gap-1.5"><Label htmlFor={`copy-${policy.id}`}>{t("copyTarget")}</Label>
          <Select value={copyTarget} onValueChange={setCopyTarget} disabled={disabled || busy}>
            <SelectTrigger id={`copy-${policy.id}`} className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="none">{t("copyNone")}</SelectItem>
              {reachable.map((target) => <SelectItem key={target.id} value={target.id}>{target.name}</SelectItem>)}
              {copyTarget !== "none" && !reachable.some((target) => target.id === copyTarget) && <SelectItem value={copyTarget}>{copyTarget}</SelectItem>}
            </SelectContent>
          </Select>
          <p className="text-xs text-muted-foreground">{t("copyTargetHint")}</p>
        </div>
        {invalid && <p role="alert" className="text-sm text-destructive sm:col-span-2">{t("invalidPolicy")}</p>}
        <div className="flex flex-wrap items-center gap-2 sm:col-span-2"><Button onClick={() => void save()} disabled={disabled || busy}>{t("save")}</Button>
          {/* A manual run of a saved policy uses its saved copy target. */}
          {policy.id && <Button variant="outline" onClick={() => onRun(policy.id)} disabled={disabled || busy || creating}><Archive data-icon="inline-start" />{t("runNow")}</Button>}
        </div>
      </CardContent>
    </Card>
  );
}

function UploadDialog({ open, onOpenChange, disabled, onUploaded }: { open: boolean; onOpenChange: (open: boolean) => void; disabled: boolean; onUploaded: () => void }) {
  const t = useTranslations("hubBackups");
  const adapter = useAdapter();
  const errorText = useBackupErrorText();
  const [file, setFile] = useState<File | null>(null);
  const [progress, setProgress] = useState<number | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [key, setKey] = useState("");
  const [askKey, setAskKey] = useState(false);
  const reset = () => { setFile(null); setKey(""); setAskKey(false); };
  async function upload() {
    if (!file) return;
    if (file.size > (file.name.endsWith(".age") ? MAX_ENCRYPTED_HUB_BACKUP_BYTES : MAX_HUB_BACKUP_BYTES)) { setError(t("errors.size")); return; }
    if (file.type && !["application/octet-stream", "application/x-tar"].includes(file.type)) { setError(t("errors.type")); return; }
    setError(""); setProgress(0); setBusy(true);
    try {
      await adapter.uploadHubBackup(file, setProgress, key.trim() || undefined);
      toast.success(t("uploadSuccess"));
      onUploaded(); onOpenChange(false); reset();
    } catch (cause) {
      const code = hubBackupErrorCode(cause);
      if (code === "backup.archive_key_required" || code === "backup.archive_key_invalid") setAskKey(true);
      setProgress(null); setError(errorText(cause));
    }
    finally { setBusy(false); }
  }
  return (
    <Dialog open={open} onOpenChange={(next) => { if (busy) return; if (!next) { setKey(""); setAskKey(false); } onOpenChange(next); }}>
      <DialogContent>
        <DialogHeader><DialogTitle>{t("uploadTitle")}</DialogTitle><DialogDescription>{t("uploadHint")}</DialogDescription></DialogHeader>
        <div className="grid gap-2"><Label htmlFor="hub-backup-file">{t("chooseFile")}</Label><Input id="hub-backup-file" type="file" accept=".tar,.age,application/octet-stream,application/x-tar" disabled={busy} onChange={(event) => { setFile(event.target.files?.[0] ?? null); setKey(""); setAskKey(false); setError(""); }} /></div>
        {askKey && <div className="grid gap-2"><Label htmlFor="hub-backup-key">{t("archiveKey")}</Label><Input id="hub-backup-key" type="password" autoComplete="off" value={key} disabled={busy} onChange={(event) => setKey(event.target.value)} /><p className="text-xs text-muted-foreground">{t("archiveKeyHint")}</p></div>}
        {progress !== null && <div role="status" className="space-y-2 text-sm">{t("uploadProgress", { percent: progress })}<Progress value={progress} aria-label={t("uploadProgress", { percent: progress })} /></div>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter><Button variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>{t("cancel")}</Button><Button disabled={disabled || !file || busy || askKey && !key.trim()} onClick={() => void upload()}>{t("uploadAction")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RestoreDialog({ run, onClose, onStarted }: { run: HubBackupRun | null; onClose: () => void; onStarted: (activityId: string) => void }) {
  const t = useTranslations("hubBackups");
  const adapter = useAdapter();
  const errorText = useBackupErrorText();
  const [accepted, setAccepted] = useState(false);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function restore() {
    if (!run || !accepted || typed !== run.id) return;
    setBusy(true); setError("");
    try { const operation = await adapter.restoreHubBackup(run.id); onStarted(operation.activityId); onClose(); }
    catch (cause) { setError(errorText(cause)); }
    finally { setBusy(false); }
  }
  return (
    <Dialog open={!!run} onOpenChange={(open) => { if (!open && !busy) onClose(); }}>
      <DialogContent>
        <DialogHeader><DialogTitle>{t("restoreTitle")}</DialogTitle><DialogDescription>{run ? t("restoreConsequences", { name: run.id, created: formatInstant(run.createdAt) }) : ""}</DialogDescription></DialogHeader>
        <div className="flex items-start gap-2"><Checkbox id="restore-safety" checked={accepted} onCheckedChange={(value) => setAccepted(value === true)} /><Label htmlFor="restore-safety" className="leading-snug">{t("restoreSafety")}</Label></div>
        <div className="grid gap-2"><Label htmlFor="restore-id">{t("restoreType")}</Label><Input id="restore-id" autoComplete="off" value={typed} onChange={(event) => setTyped(event.target.value)} placeholder={run?.id} /></div>
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        <DialogFooter><Button variant="outline" disabled={busy} onClick={onClose}>{t("cancel")}</Button><Button variant="destructive" disabled={!run || !accepted || typed !== run.id || busy} onClick={() => void restore()}>{t("restoreAction")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function DeleteDialog({ run, onClose, onDeleted }: { run: HubBackupRun | null; onClose: () => void; onDeleted: () => void }) {
  const t = useTranslations("hubBackups");
  const adapter = useAdapter();
  const errorText = useBackupErrorText();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function remove() {
    if (!run) return;
    setBusy(true); setError("");
    try {
      await adapter.deleteHubBackup(run.id);
      onDeleted(); onClose();
      toast.success(t("deleted"));
    } catch (cause) { setError(errorText(cause)); }
    finally { setBusy(false); }
  }
  return <Dialog open={!!run} onOpenChange={(open) => { if (!open && !busy) onClose(); }}>
    <DialogContent>
      <DialogHeader><DialogTitle>{t("deleteTitle")}</DialogTitle><DialogDescription>{run ? t("deleteConsequences", { name: run.id }) : ""}</DialogDescription></DialogHeader>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <DialogFooter><Button variant="outline" disabled={busy} onClick={onClose}>{t("cancel")}</Button><Button variant="destructive" disabled={!run || busy} onClick={() => void remove()}>{t("deleteAction")}</Button></DialogFooter>
    </DialogContent>
  </Dialog>;
}

export default function HubBackupsPage() {
  const t = useTranslations("hubBackups");
  const locale = useLocale();
  const adapter = useAdapter();
  const client = useQueryClient();
  const navigate = useNavigate();
  const errorText = useBackupErrorText();
  const access = useHubBackupAccess();
  const [uploadOpen, setUploadOpen] = useState(false);
  const [restoreRun, setRestoreRun] = useState<HubBackupRun | null>(null);
  const [deleteRun, setDeleteRun] = useState<HubBackupRun | null>(null);
  const [creating, setCreating] = useState(false);
  const [restoreStarted, setRestoreStarted] = useState(false);
  const [restoreActivityId, setRestoreActivityId] = useState("");
  const seenMaintenance = useRef(false);
  const [actionError, setActionError] = useState("");
  const canRead = access.data?.read === true;
  // The transport's shared observation starts the page's own detailed status read at once.
  const observed = useMaintenance();
  useEffect(() => { if (observed.active) void client.invalidateQueries({ queryKey: keys.maintenance }); }, [observed.active, client]);
  const maintenance = useQuery({ queryKey: keys.maintenance, queryFn: () => adapter.getHubBackupMaintenance(), enabled: canRead,
    refetchInterval: (query) => {
      const restoreStatus = client.getQueryData<string>(["hub-restore-activity", restoreActivityId]);
      const failed = ["failed", "cancelled", "canceled"].includes(restoreStatus ?? "");
      return query.state.data?.active || observed.active || (restoreStarted && !failed) ? 1000 : 15_000;
    }, retry: false });
  const runs = useQuery({ queryKey: keys.runs, queryFn: () => adapter.listHubBackups(), enabled: canRead && !maintenance.data?.active, refetchInterval: 2500 });
  const policies = useQuery({ queryKey: keys.policy, queryFn: () => adapter.getHubBackupPolicies(), enabled: canRead && !maintenance.data?.active });
  const copies = useQuery({ queryKey: keys.copies, queryFn: () => adapter.getHubBackupCopies(), enabled: canRead && !maintenance.data?.active });
  const [keyOpen, setKeyOpen] = useState(false);
  const storage = useQuery({ queryKey: keys.storage, queryFn: () => adapter.getHubBackupStorage(), enabled: canRead && !maintenance.data?.active, refetchInterval: 5000 });
  const activityIds = (runs.data ?? []).filter((run) => run.status !== "succeeded").map((run) => run.activityId).filter((id): id is string => !!id);
  const activity = useQuery({ queryKey: ["hub-backup-activity", activityIds.join(",")], enabled: canRead && activityIds.length > 0 && !maintenance.data?.active,
    queryFn: async () => Object.fromEntries(await Promise.all(activityIds.map(async (id) => [id, await adapter.getHubBackupActivityStatus(id).catch(() => "")] as const))),
    refetchInterval: (runs.data ?? []).some((run) => run.status === "running") ? 2000 : false,
  });
  const restoreActivity = useQuery({ queryKey: ["hub-restore-activity", restoreActivityId], enabled: !!restoreActivityId && !maintenance.data?.active,
    queryFn: () => adapter.getHubBackupActivityStatus(restoreActivityId), refetchInterval: (query) => ["success", "succeeded", "failed", "cancelled", "canceled"].includes(query.state.data ?? "") ? false : 1000, retry: false,
  });
  const restoreFailed = ["failed", "cancelled", "canceled"].includes(restoreActivity.data ?? "");

  useEffect(() => {
    if (maintenance.data?.active && maintenance.data.operation !== "backup") seenMaintenance.current = true;
    else if (seenMaintenance.current && maintenance.data) navigate("/login", { replace: true });
  }, [maintenance.data, navigate]);
  useEffect(() => {
    if (!restoreStarted || seenMaintenance.current || maintenance.data?.active) return;
    if (restoreActivity.data === "success" || restoreActivity.data === "succeeded") navigate("/login", { replace: true });
    if (restoreActivity.error instanceof AdapterOutcomeError && restoreActivity.error.outcome.kind === "error" && restoreActivity.error.outcome.status === 401) navigate("/login", { replace: true });
  }, [restoreStarted, maintenance.data?.active, restoreActivity.data, restoreActivity.error, navigate]);

  const refresh = () => { void client.invalidateQueries({ queryKey: keys.runs }); void client.invalidateQueries({ queryKey: keys.storage }); };
  const unavailable = storage.data?.reasonCode === "backup.storage_unavailable" ? t("storageUnavailable") : storage.data?.reasonCode === "backup.tools_unavailable" ? t("toolsUnavailable") : "";
  const canManage = access.data?.manage && storage.data?.available && (!restoreStarted || restoreFailed);
  const canRestore = access.data?.restore && storage.data?.available && (!restoreStarted || restoreFailed);

  async function create(policyId?: string) {
    setActionError(""); setCreating(true);
    try { await adapter.createHubBackup(policyId); refresh(); }
    catch (cause) { setActionError(errorText(cause)); }
    finally { setCreating(false); }
  }
  async function savePolicy(policy: HubBackupPolicy) {
    setActionError("");
    try {
      await adapter.saveHubBackupPolicies(policies.data?.length ? policies.data.map((entry) => entry.id === policy.id ? policy : entry) : [policy]);
      await client.invalidateQueries({ queryKey: keys.policy });
      toast.success(t("saved"));
      // The first target created the key; without it nobody can open a copy once the hub is gone.
      const after = await copies.refetch();
      if (access.data?.restore && after.data?.key.configured && !after.data.key.viewed) setKeyOpen(true);
    } catch (cause) { setActionError(errorText(cause)); }
  }
  async function download(id: string) {
    setActionError("");
    try { await adapter.downloadHubBackup(id); } catch (cause) { setActionError(errorText(cause)); }
  }

  if (maintenance.data?.active || (restoreStarted && !restoreFailed)) {
    const phase = maintenance.data?.phase ?? "draining";
    return <section role="status" className="mx-auto max-w-2xl space-y-4 rounded-xl border bg-card p-6">
      <h1 className="text-2xl font-semibold">{t(maintenance.data?.operation === "backup" ? "snapshotTitle" : "maintenanceTitle")}</h1>
      <p className="text-sm text-muted-foreground">{t(maintenance.data?.operation === "backup" ? "snapshotHint" : "maintenanceHint")}</p>
      <p className="font-medium">{maintenance.data?.operation === "backup" ? t("snapshotProgress") : t(scopedKey(MAINTENANCE_PHASE_KEYS[phase], "hubBackups."))}</p>
      <Progress value={phase === "draining" ? 33 : phase === "applying" ? 67 : 100} aria-label={t("maintenanceProgress")} />
      {phase === "blocked" && <p className="text-sm text-destructive">{t("maintenancePhase.blocked")}</p>}
    </section>;
  }
  if (access.isPending) return <Skeleton className="h-80 w-full" />;
  if (access.isError) return <QueryError error={access.error} onRetry={() => void access.refetch()} />;
  if (!canRead) return <p role="alert" className="rounded-lg border p-6">{t("accessDenied")}</p>;
  if (maintenance.isPending) return <Skeleton className="h-80 w-full" />;
  if (maintenance.isError) return <QueryError error={maintenance.error} onRetry={() => void maintenance.refetch()} />;
  return <>
    <PageHeader title={t("title")} description={t("description")} actions={<><Button variant="outline" disabled={!canRestore} onClick={() => setUploadOpen(true)}><Upload data-icon="inline-start" />{t("upload")}</Button><Button disabled={!canManage || creating} onClick={() => void create()}><Archive data-icon="inline-start" />{creating ? t("creating") : t("create")}</Button></>} />
    <div className="mb-5 grid gap-3 rounded-lg border bg-card/50 p-4 text-sm text-muted-foreground"><p>{t("scope")}</p><p>{t("sensitive")}</p></div>
    {unavailable && <p role="alert" className="mb-5 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm text-destructive">{unavailable}</p>}
    {(actionError || restoreFailed) && <p role="alert" className="mb-5 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm text-destructive">{actionError || t("errors.generic")}</p>}
    <Card className="mb-5"><CardHeader><CardTitle className="flex items-center gap-2"><HardDrive className="size-4" />{t("storage")}</CardTitle><CardDescription>{storage.data ? t("storageUsage", { used: formatBytes(storage.data.usedBytes, locale), free: formatBytes(storage.data.freeBytes, locale) }) : "–"}</CardDescription></CardHeader></Card>
    <Card className="mb-5"><CardHeader className="flex flex-row items-center justify-between"><CardTitle>{t("archives")}</CardTitle><Button size="sm" variant="ghost" onClick={refresh} aria-label={t("retry")}><RotateCw /></Button></CardHeader><CardContent>
      {runs.isError ? <QueryError error={runs.error} onRetry={() => void runs.refetch()} /> : runs.isPending ? <Skeleton className="h-48 w-full" /> : !runs.data?.length ? <EmptyState icon={<Archive />} title={t("emptyTitle")} description={t("emptyHint")} /> :
        <div className="overflow-x-auto"><Table><TableHeader><TableRow><TableHead>{t("name")}</TableHead><TableHead>{t("created")}</TableHead><TableHead>{t("size")}</TableHead><TableHead>{t("trigger")}</TableHead><TableHead>{t("status")}</TableHead><TableHead>{t("copy")}</TableHead><TableHead>{t("actions")}</TableHead></TableRow></TableHeader><TableBody>{runs.data.map((run) => {
          const state = run.activityId ? activity.data?.[run.activityId] : "";
          const status = state === "queued" ? "queued" : state === "cancelled" || state === "canceled" ? "cancelled" : run.status;
          return <TableRow key={run.id}><TableCell className="font-mono text-xs">{run.id}</TableCell><TableCell>{formatInstant(run.createdAt)}</TableCell><TableCell>{run.size ? formatBytes(run.size, locale) : "–"}</TableCell><TableCell>{t(`triggerValues.${run.trigger}`)}</TableCell><TableCell><ToneBadge tone={status === "succeeded" ? "ok" : status === "failed" ? "err" : "gray"}>{t(status === "queued" || status === "cancelled" ? `statusValues.${status}` : scopedKey(HUB_BACKUP_STATUS_KEYS[status], "hubBackups."))}</ToneBadge></TableCell><TableCell><CopyState run={run} /></TableCell><TableCell><div className="flex gap-2"><Button size="sm" variant="outline" disabled={status !== "succeeded"} onClick={() => void download(run.id)}><Download data-icon="inline-start" />{t("download")}</Button><Button size="sm" variant="outline" disabled={status !== "succeeded" || !canRestore} onClick={() => setRestoreRun(run)}>{t("restore")}</Button><Button size="sm" variant="outline" disabled={status === "running" || status === "queued" || !canManage} onClick={() => setDeleteRun(run)}><Trash2 data-icon="inline-start" />{t("delete")}</Button></div></TableCell></TableRow>;
        })}</TableBody></Table></div>}
    </CardContent></Card>
    {copies.isError ? <QueryError error={copies.error} onRetry={() => void copies.refetch()} /> : copies.data && <HubCopies copies={copies.data} queryKey={keys.copies} canShowKey={access.data?.restore === true} canManage={!!canManage} keyOpen={keyOpen} onKeyOpen={setKeyOpen} formatBytes={formatBytes} errorText={errorText} />}
    {policies.isError ? <QueryError error={policies.error} onRetry={() => void policies.refetch()} /> : policies.isPending ? <Skeleton className="h-52 w-full" /> : (policies.data?.length ? policies.data : [{ id: "", enabled: false, schedule: "0 0 3 * * *", retentionCount: 7 }]).map((policy) => <PolicyEditor key={`${policy.id}-${policy.schedule}-${policy.retentionCount}-${policy.enabled}`} policy={policy} disabled={!canManage} creating={creating} onSave={savePolicy} onRun={(policyId) => void create(policyId)} />)}
    <UploadDialog open={uploadOpen} onOpenChange={setUploadOpen} disabled={!canRestore} onUploaded={refresh} />
    <RestoreDialog key={`restore-${restoreRun?.id ?? "none"}`} run={restoreRun} onClose={() => setRestoreRun(null)} onStarted={(activityId) => { setRestoreActivityId(activityId); setRestoreStarted(true); void maintenance.refetch(); }} />
    <DeleteDialog key={`delete-${deleteRun?.id ?? "none"}`} run={deleteRun} onClose={() => setDeleteRun(null)} onDeleted={refresh} />
  </>;
}

/** Copy of an archive to its policy target; a failed copy leaves the local archive usable. */
function CopyState({ run }: { run: HubBackupRun }) {
  const t = useTranslations("hubBackups"), all = useTranslations();
  const state = run.copyState ?? "none";
  if (state === "none") return <span className="text-xs text-muted-foreground">{t("copyStates.none")}</span>;
  const code = run.copyErrorCode && backupCodeKey(run.copyErrorCode);
  return <span className="flex flex-col gap-0.5">
    <ToneBadge tone={state === "succeeded" ? run.copyFormat === "age" ? "ok" : "warn" : state === "failed" ? "err" : "gray"}>{t(state === "succeeded" ? run.copyFormat === "age" ? "copyStates.encrypted" : "copyStates.plain" : `copyStates.${state}`)}</ToneBadge>
    {state === "failed" && code && <span className="text-xs text-muted-foreground">{all(code)}</span>}
  </span>;
}
