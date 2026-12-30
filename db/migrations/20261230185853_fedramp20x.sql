-- Modify "trust_center_compliances" table
ALTER TABLE "trust_center_compliances" ADD COLUMN "date_attained" timestamptz NULL;
-- Modify "trust_center_docs" table
ALTER TABLE "trust_center_docs" ADD COLUMN "last_updated" timestamptz NULL;
-- Modify "controls" table
ALTER TABLE "controls" ADD COLUMN "requirement_level" character varying NULL, ADD COLUMN "affected_parties" jsonb NULL, ADD COLUMN "applicable_classes" jsonb NULL, ADD COLUMN "required_classes" jsonb NULL, ADD COLUMN "class_requirements" jsonb NULL, ADD COLUMN "requirement_details" jsonb NULL;
-- Modify "evidences" table
ALTER TABLE "evidences" ADD COLUMN "evidence_type" character varying NULL, ADD COLUMN "content_text" text NULL;
-- Modify "vulnerabilities" table
ALTER TABLE "vulnerabilities" ADD COLUMN "internet_reachable" boolean NULL, ADD COLUMN "likely_exploitable" boolean NULL, ADD COLUMN "evaluated_at" timestamptz NULL, ADD COLUMN "due_at" timestamptz NULL, ADD COLUMN "disposition" character varying NULL, ADD COLUMN "acceptance_rationale" text NULL, ADD COLUMN "impact_assessment" jsonb NULL;
-- Modify "trust_center_settings" table
ALTER TABLE "trust_center_settings" ADD COLUMN "overview_rich_text_enabled" boolean NULL DEFAULT false, ADD COLUMN "product_url" character varying NULL, ADD COLUMN "secure_configuration_url" character varying NULL, ADD COLUMN "programmatic_access_url" character varying NULL, ADD COLUMN "contacts" jsonb NULL, ADD COLUMN "service_overview" jsonb NULL, ADD COLUMN "service_model" character varying NULL, ADD COLUMN "deployment_model" character varying NULL, ADD COLUMN "business_category" character varying NULL, ADD COLUMN "certification_type" character varying NULL, ADD COLUMN "certification_path" character varying NULL, ADD COLUMN "certification_class" character varying NULL, ADD COLUMN "services" jsonb NULL, ADD COLUMN "api_access_enabled" boolean NULL DEFAULT false, ADD COLUMN "fedramp_checks_enabled" boolean NULL DEFAULT false;
-- Modify "notes" table
ALTER TABLE "notes" ADD COLUMN "update_type" character varying NULL DEFAULT 'GENERAL', ADD COLUMN "display_date" timestamptz NULL, ADD COLUMN "is_public" boolean NULL DEFAULT true, ADD COLUMN "change_notice" jsonb NULL;
-- Modify "standards" table
ALTER TABLE "standards" ADD COLUMN "definitions" jsonb NULL;
-- Modify "control_implementations" table
ALTER TABLE "control_implementations" ADD COLUMN "statement_type" character varying NULL DEFAULT 'IMPLEMENTATION';
-- Modify "subscribers" table
ALTER TABLE "subscribers" ADD COLUMN "subscription_types" jsonb NULL;
-- Modify "subcontrols" table
ALTER TABLE "subcontrols" ADD COLUMN "requirement_level" character varying NULL, ADD COLUMN "affected_parties" jsonb NULL, ADD COLUMN "applicable_classes" jsonb NULL, ADD COLUMN "required_classes" jsonb NULL, ADD COLUMN "class_requirements" jsonb NULL, ADD COLUMN "requirement_details" jsonb NULL;
-- Modify "system_details" table
ALTER TABLE "system_details" ADD COLUMN "ports_and_protocols" jsonb NULL;
-- Modify "access_grants" table
ALTER TABLE "access_grants" ADD COLUMN "agency" character varying NULL, ADD COLUMN "sub_agency" character varying NULL;
-- Create "access_events" table
CREATE TABLE "access_events" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "source_definition_id" character varying NULL, "source_definition_version" character varying NULL, "source_instance_id" character varying NULL, "managed_by" character varying NULL, "integration_run_id" character varying NULL, "source_key" character varying NULL, "event_id" character varying NULL, "occurred_at" timestamptz NOT NULL, "action" character varying NOT NULL, "token_id" character varying NULL, "resource_type" character varying NULL, "resource_id" character varying NULL, "resource_path" character varying NULL, "file_id" character varying NULL, "subject_id" character varying NULL, "subject_name" character varying NULL, "subject_email" character varying NULL, "host" character varying NULL, "ip_address" character varying NULL, "user_agent" character varying NULL, "access_grant_id" character varying NULL, "owner_id" character varying NULL, "trust_center_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "access_events_access_grants_access_events" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_events_organizations_access_events" FOREIGN KEY ("owner_id") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "access_events_trust_centers_access_events" FOREIGN KEY ("trust_center_id") REFERENCES "trust_centers" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- Create index "access_event_owner_id_idx" to table: "access_events"
CREATE INDEX "access_event_owner_id_idx" ON "access_events" ("owner_id");
-- Create index "accessevent_access_grant_id_occurred_at" to table: "access_events"
CREATE INDEX "accessevent_access_grant_id_occurred_at" ON "access_events" ("access_grant_id", "occurred_at");
-- Create index "accessevent_event_id" to table: "access_events"
CREATE UNIQUE INDEX "accessevent_event_id" ON "access_events" ("event_id");
-- Create index "accessevent_integration_run_id" to table: "access_events"
CREATE INDEX "accessevent_integration_run_id" ON "access_events" ("integration_run_id");
-- Create index "accessevent_source_instance_id" to table: "access_events"
CREATE INDEX "accessevent_source_instance_id" ON "access_events" ("source_instance_id");
-- Create index "accessevent_source_key" to table: "access_events"
CREATE INDEX "accessevent_source_key" ON "access_events" ("source_key");
-- Create index "accessevent_trust_center_id_occurred_at" to table: "access_events"
CREATE INDEX "accessevent_trust_center_id_occurred_at" ON "access_events" ("trust_center_id", "occurred_at");
-- Create "enrichments" table
CREATE TABLE "enrichments" ("id" character varying NOT NULL, "created_at" timestamptz NULL, "updated_at" timestamptz NULL, "created_by" character varying NULL, "updated_by" character varying NULL, "updated_by_impersonator" character varying NULL, "deleted_at" timestamptz NULL, "deleted_by" character varying NULL, "tags" jsonb NULL, "source" character varying NOT NULL, "source_url" character varying NULL, "observed_at" timestamptz NULL, "company" jsonb NULL, "contract" jsonb NULL, "security" jsonb NULL, "contacts" jsonb NULL, "products" jsonb NULL, "compliance" jsonb NULL, "documents" jsonb NULL, "links" jsonb NULL, "dependencies" jsonb NULL, "entity_id" character varying NULL, "owner_id" character varying NULL, PRIMARY KEY ("id"), CONSTRAINT "enrichments_entities_enrichments" FOREIGN KEY ("entity_id") REFERENCES "entities" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "enrichments_organizations_enrichments" FOREIGN KEY ("owner_id") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL);
-- Create index "enrichment_entity_id_idx" to table: "enrichments"
CREATE INDEX "enrichment_entity_id_idx" ON "enrichments" ("entity_id");
-- Create index "enrichment_owner_id_idx" to table: "enrichments"
CREATE INDEX "enrichment_owner_id_idx" ON "enrichments" ("owner_id");
-- Modify "groups" table
ALTER TABLE "groups" ADD COLUMN "organization_enrichment_creators" character varying NULL, ADD CONSTRAINT "groups_organizations_enrichment_creators" FOREIGN KEY ("organization_enrichment_creators") REFERENCES "organizations" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Modify "integration_runs" table
ALTER TABLE "integration_runs" ADD COLUMN "access_event_integration_runs" character varying NULL, ADD CONSTRAINT "integration_runs_access_events_integration_runs" FOREIGN KEY ("access_event_integration_runs") REFERENCES "access_events" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Modify "oauth_tokens" table
ALTER TABLE "oauth_tokens" ADD COLUMN "access_grant_id" character varying NULL, ADD CONSTRAINT "oauth_tokens_access_grants_oauth_tokens" FOREIGN KEY ("access_grant_id") REFERENCES "access_grants" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Create index "oauthtoken_access_grant_id_kind" to table: "oauth_tokens"
CREATE INDEX "oauthtoken_access_grant_id_kind" ON "oauth_tokens" ("access_grant_id", "kind");
