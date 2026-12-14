-- +goose Up
-- modify "risks" table
ALTER TABLE "risks" ALTER COLUMN "score" TYPE double precision, ALTER COLUMN "residual_score" TYPE double precision, ADD COLUMN "residual_impact" character varying NULL, ADD COLUMN "residual_likelihood" character varying NULL;

-- +goose Down
-- reverse: modify "risks" table
ALTER TABLE "risks" DROP COLUMN "residual_likelihood", DROP COLUMN "residual_impact", ALTER COLUMN "residual_score" TYPE bigint, ALTER COLUMN "score" TYPE bigint;
