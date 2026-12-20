-- Modify "control_history" table
ALTER TABLE "control_history" DROP COLUMN "source_name";
-- Modify "identity_holder_history" table
ALTER TABLE "identity_holder_history" DROP COLUMN "alternate_email";
-- Modify "review_history" table
ALTER TABLE "review_history" DROP COLUMN "state", DROP COLUMN "category", DROP COLUMN "classification", DROP COLUMN "reporter", DROP COLUMN "reviewer_id";
-- Modify "risk_history" table
ALTER TABLE "risk_history" DROP COLUMN "stakeholder_id", DROP COLUMN "delegate_id";
-- Modify "subcontrol_history" table
ALTER TABLE "subcontrol_history" DROP COLUMN "source_name";
