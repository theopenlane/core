-- Modify "entity_history" table
ALTER TABLE "entity_history" ADD COLUMN "entity_category_name" character varying NULL, ADD COLUMN "entity_category_id" character varying NULL, ADD COLUMN "vat_number" character varying NULL, ADD COLUMN "address" jsonb NULL;
