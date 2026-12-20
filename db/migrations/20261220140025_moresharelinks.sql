-- Modify "organization_branding_settings" table
ALTER TABLE "organization_branding_settings" ADD COLUMN "remove_share_link_branding" boolean NULL DEFAULT false;
-- Modify "share_links" table
ALTER TABLE "share_links" ADD COLUMN "message" character varying NULL;
