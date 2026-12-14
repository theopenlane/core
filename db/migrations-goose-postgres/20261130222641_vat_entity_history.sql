-- +goose Up
-- modify "entity_history" table
ALTER TABLE "entity_history" ADD COLUMN "entity_category_name" character varying NULL, ADD COLUMN "entity_category_id" character varying NULL, ADD COLUMN "vat_number" character varying NULL, ADD COLUMN "address" jsonb NULL;

-- +goose Down
-- reverse: modify "entity_history" table
ALTER TABLE "entity_history" DROP COLUMN "address", DROP COLUMN "vat_number", DROP COLUMN "entity_category_id", DROP COLUMN "entity_category_name";
