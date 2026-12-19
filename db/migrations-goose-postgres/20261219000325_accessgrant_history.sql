-- +goose Up
-- modify "access_grant_history" table
ALTER TABLE "access_grant_history" DROP COLUMN "agreement_required", ADD COLUMN "email_verified_at" timestamptz NULL;
-- modify "trust_center_doc_history" table
ALTER TABLE "trust_center_doc_history" DROP COLUMN "access_setting", ADD COLUMN "agreement_required" boolean NOT NULL DEFAULT true, ADD COLUMN "approval_method" character varying NOT NULL DEFAULT 'AUTOMATIC';
-- modify "trust_center_setting_history" table
ALTER TABLE "trust_center_setting_history" ADD COLUMN "access_approver_group_id" character varying NULL, ADD COLUMN "access_approval_rules" jsonb NULL;
-- create "access_grant_document_history" table
CREATE TABLE "access_grant_document_history" ("id" character varying NOT NULL, "history_time" timestamptz NOT NULL, "ref" character varying NULL, "operation" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "access_grant_id" character varying NOT NULL, "trust_center_doc_id" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'PENDING', "requested_at" timestamptz NOT NULL, "approved_at" timestamptz NULL, "approval_method" character varying NULL, "granted_by_user_id" character varying NULL, "granted_at" timestamptz NULL, "revoked_at" timestamptz NULL, "revoked_by_user_id" character varying NULL, PRIMARY KEY ("id"));
-- create index "accessgrantdocumenthistory_history_time" to table: "access_grant_document_history"
CREATE INDEX "accessgrantdocumenthistory_history_time" ON "access_grant_document_history" ("history_time");

-- +goose Down
-- reverse: create index "accessgrantdocumenthistory_history_time" to table: "access_grant_document_history"
DROP INDEX "accessgrantdocumenthistory_history_time";
-- reverse: create "access_grant_document_history" table
DROP TABLE "access_grant_document_history";
-- reverse: modify "trust_center_setting_history" table
ALTER TABLE "trust_center_setting_history" DROP COLUMN "access_approval_rules", DROP COLUMN "access_approver_group_id";
-- reverse: modify "trust_center_doc_history" table
ALTER TABLE "trust_center_doc_history" DROP COLUMN "approval_method", DROP COLUMN "agreement_required", ADD COLUMN "access_setting" character varying NOT NULL DEFAULT 'ALL_GRANTS';
-- reverse: modify "access_grant_history" table
ALTER TABLE "access_grant_history" DROP COLUMN "email_verified_at", ADD COLUMN "agreement_required" boolean NOT NULL DEFAULT false;
