-- +goose Up
-- create "access_grants" table
CREATE TABLE "access_grants" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "deleted_at" timestamptz NULL, "deleted_by" character varying NULL, "email" character varying NOT NULL, "name" character varying NULL, "company_name" character varying NULL, "status" character varying NOT NULL DEFAULT 'PENDING', "scope" character varying NOT NULL DEFAULT 'ALL', "approval_method" character varying NULL, "granted_at" timestamptz NULL, "email_verified_at" timestamptz NULL, "agreement_signed_at" timestamptz NULL, "revoked_at" timestamptz NULL, "expires_at" timestamptz NULL, "granted_by_user_id" character varying NULL, "revoked_by_user_id" character varying NULL, "owner_id" character varying NULL, "trust_center_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "access_grants_organizations_access_grants" FOREIGN KEY ("owner_id") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grants_trust_centers_access_grants" FOREIGN KEY ("trust_center_id") REFERENCES "trust_centers" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grants_users_granted_by_user" FOREIGN KEY ("granted_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grants_users_revoked_by_user" FOREIGN KEY ("revoked_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- create index "access_grant_granted_by_user_id_idx" to table: "access_grants"
CREATE INDEX "access_grant_granted_by_user_id_idx" ON "access_grants" ("granted_by_user_id");
-- create index "access_grant_owner_id_idx" to table: "access_grants"
CREATE INDEX "access_grant_owner_id_idx" ON "access_grants" ("owner_id");
-- create index "access_grant_revoked_by_user_id_idx" to table: "access_grants"
CREATE INDEX "access_grant_revoked_by_user_id_idx" ON "access_grants" ("revoked_by_user_id");
-- create index "accessgrant_trust_center_id_email" to table: "access_grants"
CREATE UNIQUE INDEX "accessgrant_trust_center_id_email" ON "access_grants" ("trust_center_id", "email") WHERE (deleted_at IS NULL);
-- modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" ADD COLUMN "agreement_required" boolean NOT NULL DEFAULT true, ADD COLUMN "approval_method" character varying NOT NULL DEFAULT 'AUTOMATIC';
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
-- modify "groups" table
ALTER TABLE "groups" ADD COLUMN "organization_access_grant_creators" character varying NULL, ADD CONSTRAINT "groups_organizations_access_grant_creators" FOREIGN KEY ("organization_access_grant_creators") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- modify "trust_center_nda_requests" table
ALTER TABLE "trust_center_nda_requests" ADD COLUMN "access_grant_id" character varying NULL, ADD CONSTRAINT "trust_center_nda_requests_access_grants_access_grant" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- create index "trust_center_nda_request_access_grant_id_idx" to table: "trust_center_nda_requests"
CREATE INDEX "trust_center_nda_request_access_grant_id_idx" ON "trust_center_nda_requests" ("access_grant_id");
-- create "trust_center_nda_request_trust_center_docs" table
CREATE TABLE "trust_center_nda_request_trust_center_docs" ("trust_center_nda_request_id" character varying NOT NULL, "trust_center_doc_id" character varying NOT NULL, PRIMARY KEY ("trust_center_nda_request_id", "trust_center_doc_id"), CONSTRAINT "trust_center_nda_request_trust_80794057ecfd8710a4324c653893bc64" FOREIGN KEY ("trust_center_nda_request_id") REFERENCES "trust_center_nda_requests" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "trust_center_nda_request_trust_center_docs_trust_center_doc_id" FOREIGN KEY ("trust_center_doc_id") REFERENCES "trust_center_docs" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "trust_center_nda_request_trust_center_docs_trust_center_doc_id_" to table: "trust_center_nda_request_trust_center_docs"
CREATE INDEX "trust_center_nda_request_trust_center_docs_trust_center_doc_id_" ON "trust_center_nda_request_trust_center_docs" ("trust_center_doc_id");
-- copy the requested documents from the "trust_center_docs" column to the "trust_center_nda_request_trust_center_docs" table
INSERT INTO "trust_center_nda_request_trust_center_docs" ("trust_center_nda_request_id", "trust_center_doc_id") SELECT "trust_center_nda_request_trust_center_docs", "id" FROM "trust_center_docs" WHERE "trust_center_nda_request_trust_center_docs" IS NOT NULL;
-- drop the copied column from the "trust_center_docs" table
ALTER TABLE "trust_center_docs" DROP COLUMN "trust_center_nda_request_trust_center_docs";
-- modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" ADD COLUMN "access_approval_rules" jsonb NULL, ADD COLUMN "access_approver_group_id" character varying NULL, ADD CONSTRAINT "trust_center_settings_groups_access_approver_group" FOREIGN KEY ("access_approver_group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- create index "trust_center_setting_access_approver_group_id_idx" to table: "trust_center_settings"
CREATE INDEX "trust_center_setting_access_approver_group_id_idx" ON "trust_center_settings" ("access_approver_group_id");

-- +goose Down
-- reverse: create index "trust_center_setting_access_approver_group_id_idx" to table: "trust_center_settings"
DROP INDEX "trust_center_setting_access_approver_group_id_idx";
-- reverse: modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" DROP CONSTRAINT "trust_center_settings_groups_access_approver_group", DROP COLUMN "access_approver_group_id", DROP COLUMN "access_approval_rules";
-- reverse: create index "trust_center_nda_request_trust_center_docs_trust_center_doc_id_" to table: "trust_center_nda_request_trust_center_docs"
DROP INDEX "trust_center_nda_request_trust_center_docs_trust_center_doc_id_";
-- reverse: create "trust_center_nda_request_trust_center_docs" table
DROP TABLE "trust_center_nda_request_trust_center_docs";
-- reverse: create index "trust_center_nda_request_access_grant_id_idx" to table: "trust_center_nda_requests"
DROP INDEX "trust_center_nda_request_access_grant_id_idx";
-- reverse: modify "trust_center_nda_requests" table
ALTER TABLE "trust_center_nda_requests" DROP CONSTRAINT "trust_center_nda_requests_access_grants_access_grant", DROP COLUMN "access_grant_id";
-- reverse: modify "groups" table
ALTER TABLE "groups" DROP CONSTRAINT "groups_organizations_access_grant_creators", DROP COLUMN "organization_access_grant_creators";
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
ALTER TABLE "trust_center_docs" DROP COLUMN "approval_method", DROP COLUMN "agreement_required", ADD COLUMN "trust_center_nda_request_trust_center_docs" character varying NULL;
-- reverse: create index "accessgrant_trust_center_id_email" to table: "access_grants"
DROP INDEX "accessgrant_trust_center_id_email";
-- reverse: create index "access_grant_revoked_by_user_id_idx" to table: "access_grants"
DROP INDEX "access_grant_revoked_by_user_id_idx";
-- reverse: create index "access_grant_owner_id_idx" to table: "access_grants"
DROP INDEX "access_grant_owner_id_idx";
-- reverse: create index "access_grant_granted_by_user_id_idx" to table: "access_grants"
DROP INDEX "access_grant_granted_by_user_id_idx";
-- reverse: create "access_grants" table
DROP TABLE "access_grants";
