-- +goose Up
-- modify "trust_center_doc_history" table
ALTER TABLE "trust_center_doc_history" ADD COLUMN "access_setting" character varying NOT NULL DEFAULT 'ALL_GRANTS';
-- modify "trust_center_nda_request_history" table
ALTER TABLE "trust_center_nda_request_history" ADD COLUMN "access_grant_id" character varying NULL;
-- create "access_grant_history" table
CREATE TABLE "access_grant_history" ("id" character varying NOT NULL, "history_time" timestamptz NOT NULL, "ref" character varying NULL, "operation" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "deleted_at" timestamptz NULL, "deleted_by" character varying NULL, "owner_id" character varying NULL, "trust_center_id" character varying NULL, "email" character varying NOT NULL, "name" character varying NULL, "company_name" character varying NULL, "status" character varying NOT NULL DEFAULT 'PENDING', "scope" character varying NOT NULL DEFAULT 'ALL', "approval_method" character varying NULL, "granted_at" timestamptz NULL, "granted_by_user_id" character varying NULL, "agreement_required" boolean NOT NULL DEFAULT false, "agreement_signed_at" timestamptz NULL, "revoked_at" timestamptz NULL, "revoked_by_user_id" character varying NULL, "expires_at" timestamptz NULL, PRIMARY KEY ("id"));
-- create index "accessgranthistory_history_time" to table: "access_grant_history"
CREATE INDEX "accessgranthistory_history_time" ON "access_grant_history" ("history_time");

-- +goose Down
-- reverse: create index "accessgranthistory_history_time" to table: "access_grant_history"
DROP INDEX "accessgranthistory_history_time";
-- reverse: create "access_grant_history" table
DROP TABLE "access_grant_history";
-- reverse: modify "trust_center_nda_request_history" table
ALTER TABLE "trust_center_nda_request_history" DROP COLUMN "access_grant_id";
-- reverse: modify "trust_center_doc_history" table
ALTER TABLE "trust_center_doc_history" DROP COLUMN "access_setting";
