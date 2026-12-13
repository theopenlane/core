-- +goose Up
-- drop index "workflowassignmenttarget_workf_699c5ebc2d2baaa6c7e976bd177928fc" from table: "workflow_assignment_targets"
DROP INDEX "workflowassignmenttarget_workf_699c5ebc2d2baaa6c7e976bd177928fc";
-- modify "workflow_assignment_targets" table
ALTER TABLE "workflow_assignment_targets" ADD COLUMN "target_email" character varying NULL;
-- create index "workflowassignmenttarget_workf_1be07fe967705fd4ab5330e3e257611b" to table: "workflow_assignment_targets"
CREATE UNIQUE INDEX "workflowassignmenttarget_workf_1be07fe967705fd4ab5330e3e257611b" ON "workflow_assignment_targets" ("workflow_assignment_id", "target_type", "target_user_id", "target_group_id", "resolver_key", "target_email") WHERE (deleted_at IS NULL);
-- create "usage_limits" table
CREATE TABLE "usage_limits" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "subject_type" character varying NOT NULL, "subject_id" character varying NULL, "match" jsonb NULL, "metric" character varying NOT NULL DEFAULT 'COUNT', "sum_field" character varying NULL, "window_seconds" bigint NOT NULL DEFAULT 0, "amount_limit" bigint NOT NULL, "enforcement" character varying NOT NULL DEFAULT 'BLOCK', "active" boolean NOT NULL DEFAULT true, "dry_run" boolean NOT NULL DEFAULT true, "description" character varying NULL, PRIMARY KEY ("id"));
-- create index "usagelimit_subject_type_subject_id" to table: "usage_limits"
CREATE INDEX "usagelimit_subject_type_subject_id" ON "usage_limits" ("subject_type", "subject_id");

-- +goose Down
-- reverse: create index "usagelimit_subject_type_subject_id" to table: "usage_limits"
DROP INDEX "usagelimit_subject_type_subject_id";
-- reverse: create "usage_limits" table
DROP TABLE "usage_limits";
-- reverse: create index "workflowassignmenttarget_workf_1be07fe967705fd4ab5330e3e257611b" to table: "workflow_assignment_targets"
DROP INDEX "workflowassignmenttarget_workf_1be07fe967705fd4ab5330e3e257611b";
-- reverse: modify "workflow_assignment_targets" table
ALTER TABLE "workflow_assignment_targets" DROP COLUMN "target_email";
-- reverse: drop index "workflowassignmenttarget_workf_699c5ebc2d2baaa6c7e976bd177928fc" from table: "workflow_assignment_targets"
CREATE UNIQUE INDEX "workflowassignmenttarget_workf_699c5ebc2d2baaa6c7e976bd177928fc" ON "workflow_assignment_targets" ("workflow_assignment_id", "target_type", "target_user_id", "target_group_id", "resolver_key") WHERE (deleted_at IS NULL);
