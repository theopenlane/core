-- +goose Up
-- modify "dns_verifications" table
ALTER TABLE "dns_verifications" DROP COLUMN "acme_challenge_path", DROP COLUMN "expected_acme_challenge_value", DROP COLUMN "acme_challenge_status", DROP COLUMN "acme_challenge_status_reason";

-- +goose Down
-- reverse: modify "dns_verifications" table
ALTER TABLE "dns_verifications" ADD COLUMN "acme_challenge_status_reason" character varying NULL, ADD COLUMN "acme_challenge_status" character varying NOT NULL DEFAULT 'INITIALIZING', ADD COLUMN "expected_acme_challenge_value" character varying NULL, ADD COLUMN "acme_challenge_path" character varying NULL;
