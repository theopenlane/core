-- +goose Up
-- modify "organization_branding_settings" table
ALTER TABLE "organization_branding_settings" ADD COLUMN "remove_share_link_branding" boolean NULL DEFAULT false;
-- modify "share_links" table
ALTER TABLE "share_links" ADD COLUMN "message" character varying NULL;

-- +goose Down
-- reverse: modify "share_links" table
ALTER TABLE "share_links" DROP COLUMN "message";
-- reverse: modify "organization_branding_settings" table
ALTER TABLE "organization_branding_settings" DROP COLUMN "remove_share_link_branding";
