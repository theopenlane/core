-- +goose Up
-- modify "oauth_tokens" table
ALTER TABLE "oauth_tokens" ADD COLUMN "parent_token_id" character varying NULL;
-- create index "oauthtoken_parent_token_id" to table: "oauth_tokens"
CREATE INDEX "oauthtoken_parent_token_id" ON "oauth_tokens" ("parent_token_id");

-- +goose Down
-- reverse: create index "oauthtoken_parent_token_id" to table: "oauth_tokens"
DROP INDEX "oauthtoken_parent_token_id";
-- reverse: modify "oauth_tokens" table
ALTER TABLE "oauth_tokens" DROP COLUMN "parent_token_id";
