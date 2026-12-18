-- +goose Up
-- modify "control_history" table
ALTER TABLE "control_history" DROP COLUMN "source_name";
-- modify "identity_holder_history" table
ALTER TABLE "identity_holder_history" DROP COLUMN "alternate_email";
-- modify "review_history" table
ALTER TABLE "review_history" DROP COLUMN "state", DROP COLUMN "category", DROP COLUMN "classification", DROP COLUMN "reporter", DROP COLUMN "reviewer_id";
-- modify "risk_history" table
ALTER TABLE "risk_history" DROP COLUMN "stakeholder_id", DROP COLUMN "delegate_id";
-- modify "subcontrol_history" table
ALTER TABLE "subcontrol_history" DROP COLUMN "source_name";

-- +goose Down
-- reverse: modify "subcontrol_history" table
ALTER TABLE "subcontrol_history" ADD COLUMN "source_name" character varying NULL;
-- reverse: modify "risk_history" table
ALTER TABLE "risk_history" ADD COLUMN "delegate_id" character varying NULL, ADD COLUMN "stakeholder_id" character varying NULL;
-- reverse: modify "review_history" table
ALTER TABLE "review_history" ADD COLUMN "reviewer_id" character varying NULL, ADD COLUMN "reporter" character varying NULL, ADD COLUMN "classification" character varying NULL, ADD COLUMN "category" character varying NULL, ADD COLUMN "state" character varying NULL;
-- reverse: modify "identity_holder_history" table
ALTER TABLE "identity_holder_history" ADD COLUMN "alternate_email" character varying NULL;
-- reverse: modify "control_history" table
ALTER TABLE "control_history" ADD COLUMN "source_name" character varying NULL;
