-- +goose Up
-- modify "controls" table
ALTER TABLE "controls" DROP COLUMN "source_name";
-- modify "entities" table
ALTER TABLE "entities" DROP COLUMN "risk_entities";
-- modify "identity_holders" table
ALTER TABLE "identity_holders" DROP COLUMN "alternate_email";
-- modify "reviews" table
ALTER TABLE "reviews" DROP COLUMN "state", DROP COLUMN "category", DROP COLUMN "classification", DROP COLUMN "reporter", DROP COLUMN "reviewer_id";
-- modify "risks" table
ALTER TABLE "risks" DROP COLUMN "stakeholder_id", DROP COLUMN "delegate_id";
-- modify "subcontrols" table
ALTER TABLE "subcontrols" DROP COLUMN "source_name";

-- +goose Down
-- reverse: modify "subcontrols" table
ALTER TABLE "subcontrols" ADD COLUMN "source_name" character varying NULL;
-- reverse: modify "risks" table
ALTER TABLE "risks" ADD COLUMN "delegate_id" character varying NULL, ADD COLUMN "stakeholder_id" character varying NULL;
-- reverse: modify "reviews" table
ALTER TABLE "reviews" ADD COLUMN "reviewer_id" character varying NULL, ADD COLUMN "reporter" character varying NULL, ADD COLUMN "classification" character varying NULL, ADD COLUMN "category" character varying NULL, ADD COLUMN "state" character varying NULL;
-- reverse: modify "identity_holders" table
ALTER TABLE "identity_holders" ADD COLUMN "alternate_email" character varying NULL;
-- reverse: modify "entities" table
ALTER TABLE "entities" ADD COLUMN "risk_entities" character varying NULL;
-- reverse: modify "controls" table
ALTER TABLE "controls" ADD COLUMN "source_name" character varying NULL;
