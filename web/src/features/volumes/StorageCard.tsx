import { useCapability } from "@/data/use-capability";
import { InfoHint } from "@/shared/components/info-hint";
import { QueryError } from "@/shared/components/page";
import { Database, FolderOpen } from "lucide-react";
import { Link } from "react-router";
import { useTranslations } from "use-intl";

import { useVolumes } from "@/data/queries";
import { formatBytes } from "@/domain/format";
import { backupAccess, volumeLabel, type Volume } from "@/domain/volumes";
import { IconTile } from "@/shared/components/tone";
import { Button } from "@/shared/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/shared/ui/card";
import { Skeleton } from "@/shared/ui/skeleton";

import { filesHref } from "./files/files-href";
import { BackupBadge, KindBadge } from "./storage-visuals";

/** Volumes and bind mounts used by a stack's services, each linked to its file browser. */
export function StorageCard({ stackId, hostId }: { stackId: string; hostId: string }) {
  const t = useTranslations("volumes.storageCard");
  const volumes = useVolumes();
  const backup = useCapability("getBackupOverview", { kind: "host", id: hostId });
  const used = (volumes.data ?? []).filter((v) => v.consumers.some((c) => c.stackId === stackId));
  // Match the tile's "No backup" state only after the owning host confirms read access.
  const noBackup = (v: Volume) => v.hostId === hostId && backup.available &&
    backupAccess(v) !== "none" && !v.backupUnavailable && v.running?.kind !== "backup" && !v.backup && !v.lastBackup;
  const counts = [
    { key: "noBackupCount", names: used.filter(noBackup).map(volumeLabel) },
    { key: "unknownSizeCount", names: used.filter(v => v.sizeUnavailable).map(volumeLabel) },
  ] as const;
  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-4">
        <CardTitle className="flex items-center gap-2.5">
          <IconTile tone="teal" size="sm">
            <Database />
          </IconTile>
          {t("title")}
        </CardTitle>
        <CardDescription className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span>{t("description")}</span>
          {!volumes.isError && counts.map(({ key, names }) => names.length > 0 && (
            <span className="inline-flex items-center gap-0.5" key={key}>
              {t(key, { count: names.length })}
              <InfoHint title={t(key, { count: names.length })}>{names.join(", ")}</InfoHint>
            </span>
          ))}
        </CardDescription>
      </CardHeader>
      <CardContent className="px-4">
        {volumes.isPending ? (
          <Skeleton className="h-24 rounded-xl" />
        ) : volumes.isError ? (
          <QueryError error={volumes.error} onRetry={() => void volumes.refetch()} />
        ) : used.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("empty")}</p>
        ) : (
          <ul className="grid grid-cols-1 gap-2 md:grid-cols-2">
            {used.map((v) => (
              <li key={v.id} className="flex min-w-0 items-center gap-3 rounded-xl border bg-card/40 p-2.5">
                <div className="min-w-0 flex-1">
                  <Link to={`/volumes/${v.id}`} className="block truncate text-sm font-medium hover:underline">
                    {volumeLabel(v)}
                  </Link>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                    <KindBadge volume={v} className="h-5 px-1.5 text-[10.5px]" />
                    {!v.sizeUnavailable && <span className="font-mono">{formatBytes(v.sizeBytes)}</span>}
                    <span className="truncate font-mono">
                      → {v.consumers.filter((c) => c.stackId === stackId).map((c) => `${c.service}:${c.target}`).join(", ")}
                    </span>
                  </div>
                </div>
                {!noBackup(v) && <BackupBadge volume={v} />}
                <Button asChild size="icon" variant="ghost" className="size-8 shrink-0">
                  <Link to={filesHref(v)} aria-label={t("files", { name: volumeLabel(v) })}>
                    <FolderOpen />
                  </Link>
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
