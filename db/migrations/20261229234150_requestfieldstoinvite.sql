-- Modify "invites" table
ALTER TABLE "invites" ADD COLUMN "join_request" boolean NULL DEFAULT false, ADD COLUMN "approved_by" character varying NULL, ADD COLUMN "approved_at" timestamptz NULL;
