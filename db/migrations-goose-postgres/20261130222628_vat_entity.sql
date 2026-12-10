-- +goose Up
-- modify "entities" table
ALTER TABLE "entities" ADD COLUMN "entity_category_name" character varying NULL, ADD COLUMN "vat_number" character varying NULL, ADD COLUMN "address" jsonb NULL, ADD COLUMN "entity_category_id" character varying NULL, ADD CONSTRAINT "entities_custom_type_enums_entity_category" FOREIGN KEY ("entity_category_id") REFERENCES "custom_type_enums" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;

-- +goose Down
-- reverse: modify "entities" table
ALTER TABLE "entities" DROP CONSTRAINT "entities_custom_type_enums_entity_category", DROP COLUMN "entity_category_id", DROP COLUMN "address", DROP COLUMN "vat_number", DROP COLUMN "entity_category_name";
