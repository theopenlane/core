-- Modify "groups" table
ALTER TABLE "groups" DROP COLUMN "assessment_blocked_groups", DROP COLUMN "assessment_editors", DROP COLUMN "assessment_viewers";
-- Create "assessment_blocked_groups" table
CREATE TABLE "assessment_blocked_groups" ("assessment_id" character varying NOT NULL, "group_id" character varying NOT NULL, PRIMARY KEY ("assessment_id", "group_id"), CONSTRAINT "assessment_blocked_groups_assessment_id" FOREIGN KEY ("assessment_id") REFERENCES "assessments" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "assessment_blocked_groups_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "assessment_blocked_groups_group_id_idx" to table: "assessment_blocked_groups"
CREATE INDEX "assessment_blocked_groups_group_id_idx" ON "assessment_blocked_groups" ("group_id");
-- Create "assessment_editors" table
CREATE TABLE "assessment_editors" ("assessment_id" character varying NOT NULL, "group_id" character varying NOT NULL, PRIMARY KEY ("assessment_id", "group_id"), CONSTRAINT "assessment_editors_assessment_id" FOREIGN KEY ("assessment_id") REFERENCES "assessments" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "assessment_editors_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "assessment_editors_group_id_idx" to table: "assessment_editors"
CREATE INDEX "assessment_editors_group_id_idx" ON "assessment_editors" ("group_id");
-- Create "assessment_viewers" table
CREATE TABLE "assessment_viewers" ("assessment_id" character varying NOT NULL, "group_id" character varying NOT NULL, PRIMARY KEY ("assessment_id", "group_id"), CONSTRAINT "assessment_viewers_assessment_id" FOREIGN KEY ("assessment_id") REFERENCES "assessments" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "assessment_viewers_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "assessment_viewers_group_id_idx" to table: "assessment_viewers"
CREATE INDEX "assessment_viewers_group_id_idx" ON "assessment_viewers" ("group_id");
