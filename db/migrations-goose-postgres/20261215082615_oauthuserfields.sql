-- +goose Up
-- modify "users" table
ALTER TABLE "users" ADD COLUMN "google_user_id" character varying NULL, ADD COLUMN "github_user_id" character varying NULL;
-- create index "user_github_user_id" to table: "users"
CREATE UNIQUE INDEX "user_github_user_id" ON "users" ("github_user_id") WHERE (deleted_at IS NULL);
-- create index "user_google_user_id" to table: "users"
CREATE UNIQUE INDEX "user_google_user_id" ON "users" ("google_user_id") WHERE (deleted_at IS NULL);

-- +goose Down
-- reverse: create index "user_google_user_id" to table: "users"
DROP INDEX "user_google_user_id";
-- reverse: create index "user_github_user_id" to table: "users"
DROP INDEX "user_github_user_id";
-- reverse: modify "users" table
ALTER TABLE "users" DROP COLUMN "github_user_id", DROP COLUMN "google_user_id";
