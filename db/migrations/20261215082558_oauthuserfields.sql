-- Modify "users" table
ALTER TABLE "users" ADD COLUMN "google_user_id" character varying NULL, ADD COLUMN "github_user_id" character varying NULL;
-- Create index "user_github_user_id" to table: "users"
CREATE UNIQUE INDEX "user_github_user_id" ON "users" ("github_user_id") WHERE (deleted_at IS NULL);
-- Create index "user_google_user_id" to table: "users"
CREATE UNIQUE INDEX "user_google_user_id" ON "users" ("google_user_id") WHERE (deleted_at IS NULL);
