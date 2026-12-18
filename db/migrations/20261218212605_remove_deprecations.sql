-- Modify "controls" table
ALTER TABLE "controls" DROP COLUMN "source_name";
-- Modify "entities" table
ALTER TABLE "entities" DROP COLUMN "risk_entities";
-- Modify "identity_holders" table
ALTER TABLE "identity_holders" DROP COLUMN "alternate_email";
-- Modify "reviews" table
ALTER TABLE "reviews" DROP COLUMN "state", DROP COLUMN "category", DROP COLUMN "classification", DROP COLUMN "reporter", DROP COLUMN "reviewer_id";
-- Modify "risks" table
ALTER TABLE "risks" DROP COLUMN "stakeholder_id", DROP COLUMN "delegate_id";
-- Modify "subcontrols" table
ALTER TABLE "subcontrols" DROP COLUMN "source_name";
