import { Database, FileCode2, FolderOpen, KeyRound } from "lucide-react";
import { useState } from "react";
import { useTranslations } from "use-intl";

import { useVolumes } from "@/data/queries";
import type { ComposeModel } from "@/domain/compose/model";
import { stackStorage } from "@/domain/volumes";
import { filesHref } from "@/features/volumes/files/files-href";
import { FileTree, type TreeNode } from "@/shared/workspace/file-tree";

export type WorkspaceFile = "compose" | "env";

const PROJECT_OPEN: ReadonlySet<string> = new Set(["project"]);

interface ComposeFileTreeProps {
  projectName: string;
  projectDir: string;
  hostProjectDir?: string;
  hostId: string;
  /** Null for a draft that was never deployed. */
  stackId: string | null;
  active: WorkspaceFile | null;
  extraFiles?: TreeNode[];
  activeExtra?: string | null;
  onOpenExtra?: (path: string, directory: boolean) => void;
  composeDirty: boolean;
  envDirty: boolean;
  model: ComposeModel | null;
  onOpen: (file: WorkspaceFile) => void;
  /** Root-relative Compose base path; defaults to compose.yaml. */
  composeFile?: string;
}

/** Compose adapter for the shared file tree: project files plus mounts linked to their file workspace. */
export function ComposeFileTree({ projectName, projectDir, stackId, active, composeDirty, envDirty, model, onOpen, extraFiles = [], activeExtra, onOpenExtra, composeFile = "compose.yaml" }: ComposeFileTreeProps) {
  const t = useTranslations("editor.files");
  const volumes = useVolumes();
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(PROJECT_OPEN);
  // Each use keeps its service, so equal targets in different services resolve to their own consumers.
  const uses = (model?.services ?? []).flatMap((s) => s.mounts.filter((m) => m.editable && m.source && m.target).map((m) => ({ source: m.source, target: m.target, service: s.key })));
  const sources = [...new Set(uses.map((u) => u.source))];

  const mounts: TreeNode[] = sources.map((source) => {
    const volume = stackId ? uses.filter((u) => u.source === source).map((u) => stackStorage(volumes.data, stackId, u, u.service)).find(Boolean) : undefined;
    const isBind = /^[./~]/.test(source);
    return {
      id: `mount:${source}`,
      name: source,
      kind: "link",
      icon: isBind ? <FolderOpen className="size-4 shrink-0" aria-hidden /> : <Database className="size-4 shrink-0" aria-hidden />,
      href: volume ? filesHref(volume) : undefined,
      hint: volume ? t("mountedOpen") : t("mountedLater"),
    };
  });

  const project: TreeNode = {
    id: "project",
    name: projectName || t("project"),
    kind: "dir",
    children: [
      { id: "compose", name: composeFile, kind: "file", icon: <FileCode2 className="nudge size-4 shrink-0" aria-hidden />, dirty: composeDirty },
      { id: "env", name: ".env", kind: "file", icon: <KeyRound className="nudge size-4 shrink-0" aria-hidden />, dirty: envDirty },
      ...extraFiles,
    ],
  };

  return (
    <FileTree
      label={t("title")}
      sections={[{ id: "project", nodes: [project] }, ...(mounts.length ? [{ id: "mounts", title: t("mounted"), nodes: mounts }] : [])]}
      activeId={activeExtra ? `extra:${activeExtra}` : active}
      expanded={expanded}
      onOpen={(node) => {
        if (node.id === "compose" || node.id === "env") return onOpen(node.id);
        if (node.id.startsWith("extra:")) onOpenExtra?.(node.id.slice(6), node.kind === "dir");
        if (node.kind === "dir") setExpanded((current) => { const next = new Set(current); if (next.has(node.id)) next.delete(node.id); else next.add(node.id); return next; });
      }}
      onToggle={(node, on) => setExpanded((current) => { const next = new Set(current); if (on) next.add(node.id); else next.delete(node.id); return next; })}
      footer={projectDir}
      footerTitle={t("projectDir")}
    />
  );
}
