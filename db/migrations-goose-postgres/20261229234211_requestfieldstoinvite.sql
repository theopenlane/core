-- +goose Up
-- modify "invites" table
ALTER TABLE "invites" ADD COLUMN "join_request" boolean NULL DEFAULT false, ADD COLUMN "approved_by" character varying NULL, ADD COLUMN "approved_at" timestamptz NULL;

-- +goose Down
-- reverse: modify "invites" table
ALTER TABLE "invites" DROP COLUMN "approved_at", DROP COLUMN "approved_by", DROP COLUMN "join_request";
