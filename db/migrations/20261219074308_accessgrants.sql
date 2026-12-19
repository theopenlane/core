-- Create "access_grants" table
CREATE TABLE "access_grants" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "deleted_at" timestamptz NULL, "deleted_by" character varying NULL, "email" character varying NOT NULL, "name" character varying NULL, "company_name" character varying NULL, "status" character varying NOT NULL DEFAULT 'PENDING', "scope" character varying NOT NULL DEFAULT 'ALL', "approval_method" character varying NULL, "granted_at" timestamptz NULL, "email_verified_at" timestamptz NULL, "agreement_signed_at" timestamptz NULL, "revoked_at" timestamptz NULL, "expires_at" timestamptz NULL, "granted_by_user_id" character varying NULL, "revoked_by_user_id" character varying NULL, "owner_id" character varying NULL, "trust_center_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "access_grants_organizations_access_grants" FOREIGN KEY ("owner_id") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grants_trust_centers_access_grants" FOREIGN KEY ("trust_center_id") REFERENCES "trust_centers" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grants_users_granted_by_user" FOREIGN KEY ("granted_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grants_users_revoked_by_user" FOREIGN KEY ("revoked_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- Create index "access_grant_granted_by_user_id_idx" to table: "access_grants"
CREATE INDEX "access_grant_granted_by_user_id_idx" ON "access_grants" ("granted_by_user_id");
-- Create index "access_grant_owner_id_idx" to table: "access_grants"
CREATE INDEX "access_grant_owner_id_idx" ON "access_grants" ("owner_id");
-- Create index "access_grant_revoked_by_user_id_idx" to table: "access_grants"
CREATE INDEX "access_grant_revoked_by_user_id_idx" ON "access_grants" ("revoked_by_user_id");
-- Create index "accessgrant_trust_center_id_email" to table: "access_grants"
CREATE UNIQUE INDEX "accessgrant_trust_center_id_email" ON "access_grants" ("trust_center_id", "email") WHERE (deleted_at IS NULL);
-- Modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" ADD COLUMN "agreement_required" boolean NOT NULL DEFAULT true, ADD COLUMN "approval_method" character varying NOT NULL DEFAULT 'AUTOMATIC';
-- Create "access_grant_documents" table
CREATE TABLE "access_grant_documents" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "status" character varying NOT NULL DEFAULT 'PENDING', "requested_at" timestamptz NOT NULL, "approved_at" timestamptz NULL, "approval_method" character varying NULL, "granted_at" timestamptz NULL, "revoked_at" timestamptz NULL, "access_grant_id" character varying NOT NULL, "trust_center_doc_id" character varying NOT NULL, "granted_by_user_id" character varying NULL, "revoked_by_user_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "access_grant_documents_access_grants_access_grant" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "access_grant_documents_trust_center_docs_trust_center_doc" FOREIGN KEY ("trust_center_doc_id") REFERENCES "trust_center_docs" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "access_grant_documents_users_granted_by_user" FOREIGN KEY ("granted_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_grant_documents_users_revoked_by_user" FOREIGN KEY ("revoked_by_user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- Create index "access_grant_document_granted_by_user_id_idx" to table: "access_grant_documents"
CREATE INDEX "access_grant_document_granted_by_user_id_idx" ON "access_grant_documents" ("granted_by_user_id");
-- Create index "access_grant_document_revoked_by_user_id_idx" to table: "access_grant_documents"
CREATE INDEX "access_grant_document_revoked_by_user_id_idx" ON "access_grant_documents" ("revoked_by_user_id");
-- Create index "access_grant_document_trust_center_doc_id_idx" to table: "access_grant_documents"
CREATE INDEX "access_grant_document_trust_center_doc_id_idx" ON "access_grant_documents" ("trust_center_doc_id");
-- Create index "accessgrantdocument_access_grant_id_trust_center_doc_id" to table: "access_grant_documents"
CREATE UNIQUE INDEX "accessgrantdocument_access_grant_id_trust_center_doc_id" ON "access_grant_documents" ("access_grant_id", "trust_center_doc_id");
-- Modify "groups" table
ALTER TABLE "groups" ADD COLUMN "organization_access_grant_creators" character varying NULL, ADD CONSTRAINT "groups_organizations_access_grant_creators" FOREIGN KEY ("organization_access_grant_creators") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Modify "trust_center_nda_requests" table
ALTER TABLE "trust_center_nda_requests" ADD COLUMN "access_grant_id" character varying NULL, ADD CONSTRAINT "trust_center_nda_requests_access_grants_access_grant" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Create index "trust_center_nda_request_access_grant_id_idx" to table: "trust_center_nda_requests"
CREATE INDEX "trust_center_nda_request_access_grant_id_idx" ON "trust_center_nda_requests" ("access_grant_id");
-- Create "trust_center_nda_request_trust_center_docs" table
CREATE TABLE "trust_center_nda_request_trust_center_docs" ("trust_center_nda_request_id" character varying NOT NULL, "trust_center_doc_id" character varying NOT NULL, PRIMARY KEY ("trust_center_nda_request_id", "trust_center_doc_id"), CONSTRAINT "trust_center_nda_request_trust_80794057ecfd8710a4324c653893bc64" FOREIGN KEY ("trust_center_nda_request_id") REFERENCES "trust_center_nda_requests" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "trust_center_nda_request_trust_center_docs_trust_center_doc_id" FOREIGN KEY ("trust_center_doc_id") REFERENCES "trust_center_docs" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "trust_center_nda_request_trust_center_docs_trust_center_doc_id_" to table: "trust_center_nda_request_trust_center_docs"
CREATE INDEX "trust_center_nda_request_trust_center_docs_trust_center_doc_id_" ON "trust_center_nda_request_trust_center_docs" ("trust_center_doc_id");
-- Copy the requested documents from the "trust_center_docs" column to the "trust_center_nda_request_trust_center_docs" table
INSERT INTO "trust_center_nda_request_trust_center_docs" ("trust_center_nda_request_id", "trust_center_doc_id") SELECT "trust_center_nda_request_trust_center_docs", "id" FROM "trust_center_docs" WHERE "trust_center_nda_request_trust_center_docs" IS NOT NULL;
-- Drop the copied column from the "trust_center_docs" table
ALTER TABLE "trust_center_docs" DROP COLUMN "trust_center_nda_request_trust_center_docs";
-- Modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" ADD COLUMN "access_approval_rules" jsonb NULL, ADD COLUMN "access_approver_group_id" character varying NULL, ADD CONSTRAINT "trust_center_settings_groups_access_approver_group" FOREIGN KEY ("access_approver_group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Create index "trust_center_setting_access_approver_group_id_idx" to table: "trust_center_settings"
CREATE INDEX "trust_center_setting_access_approver_group_id_idx" ON "trust_center_settings" ("access_approver_group_id");
