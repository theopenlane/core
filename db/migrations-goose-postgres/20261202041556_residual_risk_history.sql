-- +goose Up
-- modify "risk_history" table
ALTER TABLE "risk_history" ALTER COLUMN "score" TYPE double precision, ALTER COLUMN "residual_score" TYPE double precision, ADD COLUMN "residual_impact" character varying NULL, ADD COLUMN "residual_likelihood" character varying NULL;

-- +goose Down
-- reverse: modify "risk_history" table
ALTER TABLE "risk_history" DROP COLUMN "residual_likelihood", DROP COLUMN "residual_impact", ALTER COLUMN "residual_score" TYPE bigint, ALTER COLUMN "score" TYPE bigint;
