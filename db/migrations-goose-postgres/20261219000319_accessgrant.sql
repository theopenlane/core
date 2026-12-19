-- +goose Up
-- modify "access_grants" table
ALTER TABLE "access_grants" DROP COLUMN "agreement_required", ADD COLUMN "email_verified_at" timestamptz NULL;
-- modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" DROP COLUMN "access_setting", ADD COLUMN "agreement_required" boolean NOT NULL DEFAULT true, ADD COLUMN "approval_method" character varying NOT NULL DEFAULT 'AUTOMATIC';
-- create "access_grant_documents" table
CREATE TABLE "access_grant_documents" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "status" character varying NOT NULL DEFAULT 'PENDING', "requested_at" timestamptz NOT NULL, "approved_at" timestamptz NULL, "approval_method" character varying NULL, "granted_at" timestamptz NULL, "revoked_at" timestamptz NULL, "access_grant_id" character varying NOT NULL, "trust_center_doc_id" character varying NOT NULL, "granted_by_user_id" character varying NULL, "revoked_by_user_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "access_grant_documents_access_grants_access_grant" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "access_grant_documents_trust_center_docs_trust_center_doc" FOREIGN KEY ("trust_center_doc_id") REFERENCES "trust_center_docs" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "access_grant_documents_users_granted_by_user" FOREIGN KEY ("granted_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grant_documents_users_revoked_by_user" FOREIGN KEY ("revoked_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- create index "access_grant_document_granted_by_user_id_idx" to table: "access_grant_documents"
CREATE INDEX "access_grant_document_granted_by_user_id_idx" ON "access_grant_documents" ("granted_by_user_id");
-- create index "access_grant_document_revoked_by_user_id_idx" to table: "access_grant_documents"
CREATE INDEX "access_grant_document_revoked_by_user_id_idx" ON "access_grant_documents" ("revoked_by_user_id");
-- create index "access_grant_document_trust_center_doc_id_idx" to table: "access_grant_documents"
CREATE INDEX "access_grant_document_trust_center_doc_id_idx" ON "access_grant_documents" ("trust_center_doc_id");
-- create index "accessgrantdocument_access_grant_id_trust_center_doc_id" to table: "access_grant_documents"
CREATE UNIQUE INDEX "accessgrantdocument_access_grant_id_trust_center_doc_id" ON "access_grant_documents" ("access_grant_id", "trust_center_doc_id");
-- modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" ADD COLUMN "access_approval_rules" jsonb NULL, ADD COLUMN "access_approver_group_id" character varying NULL, ADD CONSTRAINT "trust_center_settings_groups_access_approver_group" FOREIGN KEY ("access_approver_group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- create index "trust_center_setting_access_approver_group_id_idx" to table: "trust_center_settings"
CREATE INDEX "trust_center_setting_access_approver_group_id_idx" ON "trust_center_settings" ("access_approver_group_id");

-- +goose Down
-- reverse: create index "trust_center_setting_access_approver_group_id_idx" to table: "trust_center_settings"
DROP INDEX "trust_center_setting_access_approver_group_id_idx";
-- reverse: modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" DROP CONSTRAINT "trust_center_settings_groups_access_approver_group", DROP COLUMN "access_approver_group_id", DROP COLUMN "access_approval_rules";
-- reverse: create index "accessgrantdocument_access_grant_id_trust_center_doc_id" to table: "access_grant_documents"
DROP INDEX "accessgrantdocument_access_grant_id_trust_center_doc_id";
-- reverse: create index "access_grant_document_trust_center_doc_id_idx" to table: "access_grant_documents"
DROP INDEX "access_grant_document_trust_center_doc_id_idx";
-- reverse: create index "access_grant_document_revoked_by_user_id_idx" to table: "access_grant_documents"
DROP INDEX "access_grant_document_revoked_by_user_id_idx";
-- reverse: create index "access_grant_document_granted_by_user_id_idx" to table: "access_grant_documents"
DROP INDEX "access_grant_document_granted_by_user_id_idx";
-- reverse: create "access_grant_documents" table
DROP TABLE "access_grant_documents";
-- reverse: modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" DROP COLUMN "approval_method", DROP COLUMN "agreement_required", ADD COLUMN "access_setting" character varying NOT NULL DEFAULT 'ALL_GRANTS';
-- reverse: modify "access_grants" table
ALTER TABLE "access_grants" DROP COLUMN "email_verified_at", ADD COLUMN "agreement_required" boolean NOT NULL DEFAULT false;
