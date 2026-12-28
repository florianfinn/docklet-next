-- Source: docklet-next/docs/design/volume-backups.md
-- Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
-- Retrieved: 2026-12-27
-- License: Apache-2.0
-- Deviations: Original markers for incomplete snapshots and archive copies; stacks with the same folder name.

-- +goose Up
ALTER TABLE "volume_backups" ADD COLUMN "incomplete" numeric NOT NULL DEFAULT false;
-- Copies of Hub archives on backup targets: 'tar' is the plain archive of earlier versions, 'age' the encrypted one.
ALTER TABLE "system_backup_runs" ADD COLUMN "copy_format" TEXT NOT NULL DEFAULT 'tar';
ALTER TABLE "system_backup_recovery_config" ADD COLUMN "viewed_at" datetime;
-- Stacks in different folders may have the same folder name; only the path is unique. Dropping the old
-- table deletes the tags through their foreign key, so they are kept aside and written back.
CREATE TABLE "project_tags_kept" AS SELECT "project_id","name","source","color" FROM "project_tags";
CREATE TABLE "projects_next" ("id" TEXT NOT NULL,"created_at" datetime NOT NULL DEFAULT (CAST((julianday('now') - 2440587.5) * 86400000000 AS INTEGER)),"updated_at" datetime,"name" TEXT NOT NULL,"dir_name" TEXT,"path" TEXT NOT NULL,"status" TEXT NOT NULL,"status_reason" TEXT,"service_count" INTEGER NOT NULL DEFAULT 0,"running_count" INTEGER NOT NULL DEFAULT 0,"compose_project_name" TEXT,"image_refs_json" TEXT NOT NULL DEFAULT '',"build_image_refs_json" TEXT,"is_archived" numeric NOT NULL DEFAULT false,"archived_at" datetime,PRIMARY KEY ("id"));
INSERT INTO "projects_next" ("id","created_at","updated_at","name","dir_name","path","status","status_reason","service_count","running_count","compose_project_name","image_refs_json","build_image_refs_json","is_archived","archived_at") SELECT "id","created_at","updated_at","name","dir_name","path","status","status_reason","service_count","running_count","compose_project_name","image_refs_json","build_image_refs_json","is_archived","archived_at" FROM "projects";
DROP TABLE "projects";
ALTER TABLE "projects_next" RENAME TO "projects";
CREATE INDEX idx_projects_dir_name_not_null ON projects (dir_name) WHERE (dir_name IS NOT NULL);
CREATE INDEX `idx_projects_is_archived` ON `projects`(`is_archived`);
CREATE INDEX `idx_projects_name` ON `projects`(`name`);
CREATE UNIQUE INDEX `idx_projects_path` ON `projects`(`path`);
CREATE INDEX idx_projects_status ON projects (status);
INSERT INTO "project_tags" ("project_id","name","source","color") SELECT "project_id","name","source","color" FROM "project_tags_kept";
DROP TABLE "project_tags_kept";
