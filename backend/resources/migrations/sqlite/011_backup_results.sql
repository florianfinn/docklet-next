-- Source: docklet-next/docs/design/volume-backups.md
-- Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
-- Retrieved: 2026-12-27
-- License: Apache-2.0
-- Deviations: Original marker for snapshots that lack unreadable source files.

-- +goose Up
ALTER TABLE "volume_backups" ADD COLUMN "incomplete" numeric NOT NULL DEFAULT false;
