-- +goose Up
-- modify "user_history" table
ALTER TABLE "user_history" ADD COLUMN "google_user_id" character varying NULL, ADD COLUMN "github_user_id" character varying NULL;

-- +goose Down
-- reverse: modify "user_history" table
ALTER TABLE "user_history" DROP COLUMN "github_user_id", DROP COLUMN "google_user_id";
