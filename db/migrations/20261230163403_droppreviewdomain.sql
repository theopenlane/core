-- Modify "dns_verifications" table
ALTER TABLE "dns_verifications" DROP COLUMN "acme_challenge_path", DROP COLUMN "expected_acme_challenge_value", DROP COLUMN "acme_challenge_status", DROP COLUMN "acme_challenge_status_reason";
