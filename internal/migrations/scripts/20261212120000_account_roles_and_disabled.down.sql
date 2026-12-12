DROP INDEX IF EXISTS idx_credentials_created_at;

ALTER TABLE credentials
    DROP COLUMN IF EXISTS disabled_at,
    DROP COLUMN IF EXISTS disabled;

DROP TABLE IF EXISTS account_roles;
