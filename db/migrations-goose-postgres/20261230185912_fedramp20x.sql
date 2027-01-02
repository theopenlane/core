-- +goose Up
-- modify "trust_center_compliances" table
ALTER TABLE "trust_center_compliances" ADD COLUMN "date_attained" timestamptz NULL;
-- modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" ADD COLUMN "last_updated" timestamptz NULL;
-- modify "controls" table
ALTER TABLE "controls" ADD COLUMN "requirement_level" character varying NULL, ADD COLUMN "affected_parties" jsonb NULL, ADD COLUMN "applicable_classes" jsonb NULL, ADD COLUMN "required_classes" jsonb NULL, ADD COLUMN "class_requirements" jsonb NULL, ADD COLUMN "requirement_details" jsonb NULL;
-- modify "evidences" table
ALTER TABLE "evidences" ADD COLUMN "evidence_type" character varying NULL, ADD COLUMN "content_text" text NULL;
-- modify "vulnerabilities" table
ALTER TABLE "vulnerabilities" ADD COLUMN "internet_reachable" boolean NULL, ADD COLUMN "likely_exploitable" boolean NULL, ADD COLUMN "evaluated_at" timestamptz NULL, ADD COLUMN "due_at" timestamptz NULL, ADD COLUMN "disposition" character varying NULL, ADD COLUMN "acceptance_rationale" text NULL, ADD COLUMN "impact_assessment" jsonb NULL;
-- modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" ADD COLUMN "overview_rich_text_enabled" boolean NULL DEFAULT false, ADD COLUMN "product_url" character varying NULL, ADD COLUMN "secure_configuration_url" character varying NULL, ADD COLUMN "programmatic_access_url" character varying NULL, ADD COLUMN "contacts" jsonb NULL, ADD COLUMN "service_overview" jsonb NULL, ADD COLUMN "service_model" character varying NULL, ADD COLUMN "deployment_model" character varying NULL, ADD COLUMN "business_category" character varying NULL, ADD COLUMN "certification_type" character varying NULL, ADD COLUMN "certification_path" character varying NULL, ADD COLUMN "certification_class" character varying NULL, ADD COLUMN "services" jsonb NULL, ADD COLUMN "api_access_enabled" boolean NULL DEFAULT false, ADD COLUMN "fedramp_checks_enabled" boolean NULL DEFAULT false;
-- modify "notes" table
ALTER TABLE "notes" ADD COLUMN "update_type" character varying NULL DEFAULT 'GENERAL', ADD COLUMN "display_date" timestamptz NULL, ADD COLUMN "is_public" boolean NULL DEFAULT true, ADD COLUMN "change_notice" jsonb NULL;
-- modify "standards" table
ALTER TABLE "standards" ADD COLUMN "definitions" jsonb NULL;
-- modify "control_implementations" table
ALTER TABLE "control_implementations" ADD COLUMN "statement_type" character varying NULL DEFAULT 'IMPLEMENTATION';
-- modify "subscribers" table
ALTER TABLE "subscribers" ADD COLUMN "subscription_types" jsonb NULL;
-- modify "subcontrols" table
ALTER TABLE "subcontrols" ADD COLUMN "requirement_level" character varying NULL, ADD COLUMN "affected_parties" jsonb NULL, ADD COLUMN "applicable_classes" jsonb NULL, ADD COLUMN "required_classes" jsonb NULL, ADD COLUMN "class_requirements" jsonb NULL, ADD COLUMN "requirement_details" jsonb NULL;
-- modify "system_details" table
ALTER TABLE "system_details" ADD COLUMN "ports_and_protocols" jsonb NULL;
-- modify "access_grants" table
ALTER TABLE "access_grants" ADD COLUMN "agency" character varying NULL, ADD COLUMN "sub_agency" character varying NULL;
-- create "access_events" table
CREATE TABLE "access_events" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "source_definition_id" character varying NULL, "source_definition_version" character varying NULL, "source_instance_id" character varying NULL, "managed_by" character varying NULL, "integration_run_id" character varying NULL, "source_key" character varying NULL, "event_id" character varying NULL, "occurred_at" timestamptz NOT NULL, "action" character varying NOT NULL, "token_id" character varying NULL, "resource_type" character varying NULL, "resource_id" character varying NULL, "resource_path" character varying NULL, "file_id" character varying NULL, "subject_id" character varying NULL, "subject_name" character varying NULL, "subject_email" character varying NULL, "host" character varying NULL, "ip_address" character varying NULL, "user_agent" character varying NULL, "access_grant_id" character varying NULL, "owner_id" character varying NULL, "trust_center_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "access_events_access_grants_access_events" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_events_organizations_access_events" FOREIGN KEY ("owner_id") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_events_trust_centers_access_events" FOREIGN KEY ("trust_center_id") REFERENCES "trust_centers" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- create index "access_event_owner_id_idx" to table: "access_events"
CREATE INDEX "access_event_owner_id_idx" ON "access_events" ("owner_id");
-- create index "accessevent_access_grant_id_occurred_at" to table: "access_events"
CREATE INDEX "accessevent_access_grant_id_occurred_at" ON "access_events" ("access_grant_id", "occurred_at");
-- create index "accessevent_event_id" to table: "access_events"
CREATE UNIQUE INDEX "accessevent_event_id" ON "access_events" ("event_id");
-- create index "accessevent_integration_run_id" to table: "access_events"
CREATE INDEX "accessevent_integration_run_id" ON "access_events" ("integration_run_id");
-- create index "accessevent_source_instance_id" to table: "access_events"
CREATE INDEX "accessevent_source_instance_id" ON "access_events" ("source_instance_id");
-- create index "accessevent_source_key" to table: "access_events"
CREATE INDEX "accessevent_source_key" ON "access_events" ("source_key");
-- create index "accessevent_trust_center_id_occurred_at" to table: "access_events"
CREATE INDEX "accessevent_trust_center_id_occurred_at" ON "access_events" ("trust_center_id", "occurred_at");
-- create "enrichments" table
CREATE TABLE "enrichments" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "deleted_at" timestamptz NULL, "deleted_by" character varying NULL, "tags" jsonb NULL, "source" character varying NOT NULL, "source_url" character varying NULL, "observed_at" timestamptz NULL, "company" jsonb NULL, "contract" jsonb NULL, "security" jsonb NULL, "contacts" jsonb NULL, "products" jsonb NULL, "compliance" jsonb NULL, "documents" jsonb NULL, "links" jsonb NULL, "dependencies" jsonb NULL, "entity_id" character varying NULL, "owner_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "enrichments_entities_enrichments" FOREIGN KEY ("entity_id") REFERENCES "entities" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "enrichments_organizations_enrichments" FOREIGN KEY ("owner_id") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- create index "enrichment_entity_id_idx" to table: "enrichments"
CREATE INDEX "enrichment_entity_id_idx" ON "enrichments" ("entity_id");
-- create index "enrichment_owner_id_idx" to table: "enrichments"
CREATE INDEX "enrichment_owner_id_idx" ON "enrichments" ("owner_id");
-- modify "groups" table
ALTER TABLE "groups" ADD COLUMN "organization_enrichment_creators" character varying NULL, ADD CONSTRAINT "groups_organizations_enrichment_creators" FOREIGN KEY ("organization_enrichment_creators") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- modify "integration_runs" table
ALTER TABLE "integration_runs" ADD COLUMN "access_event_integration_runs" character varying NULL, ADD CONSTRAINT "integration_runs_access_events_integration_runs" FOREIGN KEY ("access_event_integration_runs") REFERENCES "access_events" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- modify "oauth_tokens" table
ALTER TABLE "oauth_tokens" ADD COLUMN "access_grant_id" character varying NULL, ADD CONSTRAINT "oauth_tokens_access_grants_oauth_tokens" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- create index "oauthtoken_access_grant_id_kind" to table: "oauth_tokens"
CREATE INDEX "oauthtoken_access_grant_id_kind" ON "oauth_tokens" ("access_grant_id", "kind");

-- +goose Down
-- reverse: create index "oauthtoken_access_grant_id_kind" to table: "oauth_tokens"
DROP INDEX "oauthtoken_access_grant_id_kind";
-- reverse: modify "oauth_tokens" table
ALTER TABLE "oauth_tokens" DROP CONSTRAINT "oauth_tokens_access_grants_oauth_tokens", DROP COLUMN "access_grant_id";
-- reverse: modify "integration_runs" table
ALTER TABLE "integration_runs" DROP CONSTRAINT "integration_runs_access_events_integration_runs", DROP COLUMN "access_event_integration_runs";
-- reverse: modify "groups" table
ALTER TABLE "groups" DROP CONSTRAINT "groups_organizations_enrichment_creators", DROP COLUMN "organization_enrichment_creators";
-- reverse: create index "enrichment_owner_id_idx" to table: "enrichments"
DROP INDEX "enrichment_owner_id_idx";
-- reverse: create index "enrichment_entity_id_idx" to table: "enrichments"
DROP INDEX "enrichment_entity_id_idx";
-- reverse: create "enrichments" table
DROP TABLE "enrichments";
-- reverse: create index "accessevent_trust_center_id_occurred_at" to table: "access_events"
DROP INDEX "accessevent_trust_center_id_occurred_at";
-- reverse: create index "accessevent_source_key" to table: "access_events"
DROP INDEX "accessevent_source_key";
-- reverse: create index "accessevent_source_instance_id" to table: "access_events"
DROP INDEX "accessevent_source_instance_id";
-- reverse: create index "accessevent_integration_run_id" to table: "access_events"
DROP INDEX "accessevent_integration_run_id";
-- reverse: create index "accessevent_event_id" to table: "access_events"
DROP INDEX "accessevent_event_id";
-- reverse: create index "accessevent_access_grant_id_occurred_at" to table: "access_events"
DROP INDEX "accessevent_access_grant_id_occurred_at";
-- reverse: create index "access_event_owner_id_idx" to table: "access_events"
DROP INDEX "access_event_owner_id_idx";
-- reverse: create "access_events" table
DROP TABLE "access_events";
-- reverse: modify "access_grants" table
ALTER TABLE "access_grants" DROP COLUMN "sub_agency", DROP COLUMN "agency";
-- reverse: modify "system_details" table
ALTER TABLE "system_details" DROP COLUMN "ports_and_protocols";
-- reverse: modify "subcontrols" table
ALTER TABLE "subcontrols" DROP COLUMN "requirement_details", DROP COLUMN "class_requirements", DROP COLUMN "required_classes", DROP COLUMN "applicable_classes", DROP COLUMN "affected_parties", DROP COLUMN "requirement_level";
-- reverse: modify "subscribers" table
ALTER TABLE "subscribers" DROP COLUMN "subscription_types";
-- reverse: modify "control_implementations" table
ALTER TABLE "control_implementations" DROP COLUMN "statement_type";
-- reverse: modify "standards" table
ALTER TABLE "standards" DROP COLUMN "definitions";
-- reverse: modify "notes" table
ALTER TABLE "notes" DROP COLUMN "change_notice", DROP COLUMN "is_public", DROP COLUMN "display_date", DROP COLUMN "update_type";
-- reverse: modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" DROP COLUMN "fedramp_checks_enabled", DROP COLUMN "api_access_enabled", DROP COLUMN "services", DROP COLUMN "certification_class", DROP COLUMN "certification_path", DROP COLUMN "certification_type", DROP COLUMN "business_category", DROP COLUMN "deployment_model", DROP COLUMN "service_model", DROP COLUMN "service_overview", DROP COLUMN "contacts", DROP COLUMN "programmatic_access_url", DROP COLUMN "secure_configuration_url", DROP COLUMN "product_url", DROP COLUMN "overview_rich_text_enabled";
-- reverse: modify "vulnerabilities" table
ALTER TABLE "vulnerabilities" DROP COLUMN "impact_assessment", DROP COLUMN "acceptance_rationale", DROP COLUMN "disposition", DROP COLUMN "due_at", DROP COLUMN "evaluated_at", DROP COLUMN "likely_exploitable", DROP COLUMN "internet_reachable";
-- reverse: modify "evidences" table
ALTER TABLE "evidences" DROP COLUMN "content_text", DROP COLUMN "evidence_type";
-- reverse: modify "controls" table
ALTER TABLE "controls" DROP COLUMN "requirement_details", DROP COLUMN "class_requirements", DROP COLUMN "required_classes", DROP COLUMN "applicable_classes", DROP COLUMN "affected_parties", DROP COLUMN "requirement_level";
-- reverse: modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" DROP COLUMN "last_updated";
-- reverse: modify "trust_center_compliances" table
ALTER TABLE "trust_center_compliances" DROP COLUMN "date_attained";
