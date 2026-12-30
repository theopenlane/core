-- +goose Up
-- drop index "invite_recipient_owner_id" from table: "invites"
DROP INDEX "invite_recipient_owner_id";
-- modify "invites" table
ALTER TABLE "invites" ADD COLUMN "join_request" boolean NULL DEFAULT false, ADD COLUMN "approved_by" character varying NULL, ADD COLUMN "approved_at" timestamptz NULL;
-- create index "invite_recipient_owner_id" to table: "invites"
CREATE UNIQUE INDEX "invite_recipient_owner_id" ON "invites" ("recipient", "owner_id") WHERE ((deleted_at IS NULL) AND ((status)::text <> ALL ((ARRAY['INVITATION_ACCEPTED'::character varying, 'INVITATION_DECLINED'::character varying])::text[])));

-- +goose Down
-- reverse: create index "invite_recipient_owner_id" to table: "invites"
DROP INDEX "invite_recipient_owner_id";
-- reverse: modify "invites" table
ALTER TABLE "invites" DROP COLUMN "approved_at", DROP COLUMN "approved_by", DROP COLUMN "join_request";
-- reverse: drop index "invite_recipient_owner_id" from table: "invites"
CREATE UNIQUE INDEX "invite_recipient_owner_id" ON "invites" ("recipient", "owner_id") WHERE (deleted_at IS NULL);
