-- +goose Up
-- modify "workflow_assignment_target_history" table
ALTER TABLE "workflow_assignment_target_history" ADD COLUMN "target_email" character varying NULL;

-- +goose Down
-- reverse: modify "workflow_assignment_target_history" table
ALTER TABLE "workflow_assignment_target_history" DROP COLUMN "target_email";
