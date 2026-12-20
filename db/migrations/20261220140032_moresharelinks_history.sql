-- Modify "organization_branding_setting_history" table
ALTER TABLE "organization_branding_setting_history" ADD COLUMN "remove_share_link_branding" boolean NULL DEFAULT false;
