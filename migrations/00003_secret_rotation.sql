-- +goose Up
ALTER TABLE endpoints ADD COLUMN previous_secret text, ADD COLUMN previous_valid_until timestamptz;
ALTER TABLE endpoints ADD CONSTRAINT endpoints_previous_secret_pair CHECK ((previous_secret IS NULL) = (previous_valid_until IS NULL));
-- +goose Down
ALTER TABLE endpoints DROP CONSTRAINT endpoints_previous_secret_pair, DROP COLUMN previous_valid_until, DROP COLUMN previous_secret;
