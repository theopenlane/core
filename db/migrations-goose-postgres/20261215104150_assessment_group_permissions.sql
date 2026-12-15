-- +goose Up
-- modify "groups" table
ALTER TABLE "groups" DROP COLUMN "assessment_blocked_groups", DROP COLUMN "assessment_editors", DROP COLUMN "assessment_viewers";
-- create "assessment_blocked_groups" table
CREATE TABLE "assessment_blocked_groups" ("assessment_id" character varying NOT NULL, "group_id" character varying NOT NULL, PRIMARY KEY ("assessment_id", "group_id"), CONSTRAINT "assessment_blocked_groups_assessment_id" FOREIGN KEY ("assessment_id") REFERENCES "assessments" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "assessment_blocked_groups_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "assessment_blocked_groups_group_id_idx" to table: "assessment_blocked_groups"
CREATE INDEX "assessment_blocked_groups_group_id_idx" ON "assessment_blocked_groups" ("group_id");
-- create "assessment_editors" table
CREATE TABLE "assessment_editors" ("assessment_id" character varying NOT NULL, "group_id" character varying NOT NULL, PRIMARY KEY ("assessment_id", "group_id"), CONSTRAINT "assessment_editors_assessment_id" FOREIGN KEY ("assessment_id") REFERENCES "assessments" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "assessment_editors_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "assessment_editors_group_id_idx" to table: "assessment_editors"
CREATE INDEX "assessment_editors_group_id_idx" ON "assessment_editors" ("group_id");
-- create "assessment_viewers" table
CREATE TABLE "assessment_viewers" ("assessment_id" character varying NOT NULL, "group_id" character varying NOT NULL, PRIMARY KEY ("assessment_id", "group_id"), CONSTRAINT "assessment_viewers_assessment_id" FOREIGN KEY ("assessment_id") REFERENCES "assessments" ("id") ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT "assessment_viewers_group_id" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "assessment_viewers_group_id_idx" to table: "assessment_viewers"
CREATE INDEX "assessment_viewers_group_id_idx" ON "assessment_viewers" ("group_id");

-- +goose Down
-- reverse: create index "assessment_viewers_group_id_idx" to table: "assessment_viewers"
DROP INDEX "assessment_viewers_group_id_idx";
-- reverse: create "assessment_viewers" table
DROP TABLE "assessment_viewers";
-- reverse: create index "assessment_editors_group_id_idx" to table: "assessment_editors"
DROP INDEX "assessment_editors_group_id_idx";
-- reverse: create "assessment_editors" table
DROP TABLE "assessment_editors";
-- reverse: create index "assessment_blocked_groups_group_id_idx" to table: "assessment_blocked_groups"
DROP INDEX "assessment_blocked_groups_group_id_idx";
-- reverse: create "assessment_blocked_groups" table
DROP TABLE "assessment_blocked_groups";
-- reverse: modify "groups" table
ALTER TABLE "groups" ADD COLUMN "assessment_viewers" character varying NULL, ADD COLUMN "assessment_editors" character varying NULL, ADD COLUMN "assessment_blocked_groups" character varying NULL;
