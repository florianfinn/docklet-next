-- Source: docklet-next/issues/703
-- Revision: 5a6d591d1f6e0dbc2052ff01e8c938cbfa7326bc
-- Retrieved: 2026-11-29
-- License: Apache-2.0
-- Deviations: Original stop acknowledgements bound to the Docker start generation.

-- +goose Up
CREATE TABLE "runtime_stop_intents_next" ("container_id" TEXT NOT NULL,"started_at" TEXT NOT NULL,"container_name" TEXT NOT NULL,"project_id" TEXT NOT NULL,"recorded_at" datetime NOT NULL,PRIMARY KEY ("container_id","started_at"));
INSERT INTO "runtime_stop_intents_next" ("container_id","started_at","container_name","project_id","recorded_at") SELECT "container_id",'',"container_name","project_id","recorded_at" FROM "runtime_stop_intents";
DROP TABLE "runtime_stop_intents";
ALTER TABLE "runtime_stop_intents_next" RENAME TO "runtime_stop_intents";
