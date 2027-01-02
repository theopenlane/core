-- +goose Up
-- modify "access_grant_history" table
ALTER TABLE "access_grant_history" ADD COLUMN "agency" character varying NULL, ADD COLUMN "sub_agency" character varying NULL;
-- modify "control_history" table
ALTER TABLE "control_history" ADD COLUMN "requirement_level" character varying NULL, ADD COLUMN "affected_parties" jsonb NULL, ADD COLUMN "applicable_classes" jsonb NULL, ADD COLUMN "required_classes" jsonb NULL, ADD COLUMN "class_requirements" jsonb NULL, ADD COLUMN "requirement_details" jsonb NULL;
-- modify "control_implementation_history" table
ALTER TABLE "control_implementation_history" ADD COLUMN "statement_type" character varying NULL DEFAULT 'IMPLEMENTATION';
-- modify "evidence_history" table
ALTER TABLE "evidence_history" ADD COLUMN "evidence_type" character varying NULL, ADD COLUMN "content_text" text NULL;
-- modify "note_history" table
ALTER TABLE "note_history" ADD COLUMN "update_type" character varying NULL DEFAULT 'GENERAL', ADD COLUMN "display_date" timestamptz NULL, ADD COLUMN "is_public" boolean NULL DEFAULT true, ADD COLUMN "change_notice" jsonb NULL;
-- modify "standard_history" table
ALTER TABLE "standard_history" ADD COLUMN "definitions" jsonb NULL;
-- modify "subcontrol_history" table
ALTER TABLE "subcontrol_history" ADD COLUMN "requirement_level" character varying NULL, ADD COLUMN "affected_parties" jsonb NULL, ADD COLUMN "applicable_classes" jsonb NULL, ADD COLUMN "required_classes" jsonb NULL, ADD COLUMN "class_requirements" jsonb NULL, ADD COLUMN "requirement_details" jsonb NULL;
-- modify "system_detail_history" table
ALTER TABLE "system_detail_history" ADD COLUMN "ports_and_protocols" jsonb NULL;
-- modify "trust_center_compliance_history" table
ALTER TABLE "trust_center_compliance_history" ADD COLUMN "date_attained" timestamptz NULL;
-- modify "trust_center_doc_history" table
ALTER TABLE "trust_center_doc_history" ADD COLUMN "last_updated" timestamptz NULL;
-- modify "trust_center_setting_history" table
ALTER TABLE "trust_center_setting_history" ADD COLUMN "overview_rich_text_enabled" boolean NULL DEFAULT false, ADD COLUMN "product_url" character varying NULL, ADD COLUMN "secure_configuration_url" character varying NULL, ADD COLUMN "programmatic_access_url" character varying NULL, ADD COLUMN "contacts" jsonb NULL, ADD COLUMN "service_overview" jsonb NULL, ADD COLUMN "service_model" character varying NULL, ADD COLUMN "deployment_model" character varying NULL, ADD COLUMN "business_category" character varying NULL, ADD COLUMN "certification_type" character varying NULL, ADD COLUMN "certification_path" character varying NULL, ADD COLUMN "certification_class" character varying NULL, ADD COLUMN "services" jsonb NULL, ADD COLUMN "api_access_enabled" boolean NULL DEFAULT false, ADD COLUMN "fedramp_checks_enabled" boolean NULL DEFAULT false;
-- modify "vulnerability_history" table
ALTER TABLE "vulnerability_history" ADD COLUMN "internet_reachable" boolean NULL, ADD COLUMN "likely_exploitable" boolean NULL, ADD COLUMN "evaluated_at" timestamptz NULL, ADD COLUMN "due_at" timestamptz NULL, ADD COLUMN "disposition" character varying NULL, ADD COLUMN "acceptance_rationale" text NULL, ADD COLUMN "impact_assessment" jsonb NULL;
-- create "enrichment_history" table
CREATE TABLE "enrichment_history" ("id" character varying NOT NULL, "history_time" timestamptz NOT NULL, "ref" character varying NULL, "operation" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "deleted_at" timestamptz NULL, "deleted_by" character varying NULL, "tags" jsonb NULL, "owner_id" character varying NULL, "source" character varying NOT NULL, "source_url" character varying NULL, "observed_at" timestamptz NULL, "entity_id" character varying NULL, "company" jsonb NULL, "contract" jsonb NULL, "security" jsonb NULL, "contacts" jsonb NULL, "products" jsonb NULL, "compliance" jsonb NULL, "documents" jsonb NULL, "links" jsonb NULL, "dependencies" jsonb NULL, PRIMARY KEY ("id"));
-- create index "enrichmenthistory_history_time" to table: "enrichment_history"
CREATE INDEX "enrichmenthistory_history_time" ON "enrichment_history" ("history_time");

-- +goose Down
-- reverse: create index "enrichmenthistory_history_time" to table: "enrichment_history"
DROP INDEX "enrichmenthistory_history_time";
-- reverse: create "enrichment_history" table
DROP TABLE "enrichment_history";
-- reverse: modify "vulnerability_history" table
ALTER TABLE "vulnerability_history" DROP COLUMN "impact_assessment", DROP COLUMN "acceptance_rationale", DROP COLUMN "disposition", DROP COLUMN "due_at", DROP COLUMN "evaluated_at", DROP COLUMN "likely_exploitable", DROP COLUMN "internet_reachable";
-- reverse: modify "trust_center_setting_history" table
ALTER TABLE "trust_center_setting_history" DROP COLUMN "fedramp_checks_enabled", DROP COLUMN "api_access_enabled", DROP COLUMN "services", DROP COLUMN "certification_class", DROP COLUMN "certification_path", DROP COLUMN "certification_type", DROP COLUMN "business_category", DROP COLUMN "deployment_model", DROP COLUMN "service_model", DROP COLUMN "service_overview", DROP COLUMN "contacts", DROP COLUMN "programmatic_access_url", DROP COLUMN "secure_configuration_url", DROP COLUMN "product_url", DROP COLUMN "overview_rich_text_enabled";
-- reverse: modify "trust_center_doc_history" table
ALTER TABLE "trust_center_doc_history" DROP COLUMN "last_updated";
-- reverse: modify "trust_center_compliance_history" table
ALTER TABLE "trust_center_compliance_history" DROP COLUMN "date_attained";
-- reverse: modify "system_detail_history" table
ALTER TABLE "system_detail_history" DROP COLUMN "ports_and_protocols";
-- reverse: modify "subcontrol_history" table
ALTER TABLE "subcontrol_history" DROP COLUMN "requirement_details", DROP COLUMN "class_requirements", DROP COLUMN "required_classes", DROP COLUMN "applicable_classes", DROP COLUMN "affected_parties", DROP COLUMN "requirement_level";
-- reverse: modify "standard_history" table
ALTER TABLE "standard_history" DROP COLUMN "definitions";
-- reverse: modify "note_history" table
ALTER TABLE "note_history" DROP COLUMN "change_notice", DROP COLUMN "is_public", DROP COLUMN "display_date", DROP COLUMN "update_type";
-- reverse: modify "evidence_history" table
ALTER TABLE "evidence_history" DROP COLUMN "content_text", DROP COLUMN "evidence_type";
-- reverse: modify "control_implementation_history" table
ALTER TABLE "control_implementation_history" DROP COLUMN "statement_type";
-- reverse: modify "control_history" table
ALTER TABLE "control_history" DROP COLUMN "requirement_details", DROP COLUMN "class_requirements", DROP COLUMN "required_classes", DROP COLUMN "applicable_classes", DROP COLUMN "affected_parties", DROP COLUMN "requirement_level";
-- reverse: modify "access_grant_history" table
ALTER TABLE "access_grant_history" DROP COLUMN "sub_agency", DROP COLUMN "agency";
