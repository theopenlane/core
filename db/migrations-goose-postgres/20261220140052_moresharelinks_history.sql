-- +goose Up
-- modify "organization_branding_setting_history" table
ALTER TABLE "organization_branding_setting_history" ADD COLUMN "remove_share_link_branding" boolean NULL DEFAULT false;

-- +goose Down
-- reverse: modify "organization_branding_setting_history" table
ALTER TABLE "organization_branding_setting_history" DROP COLUMN "remove_share_link_branding";
