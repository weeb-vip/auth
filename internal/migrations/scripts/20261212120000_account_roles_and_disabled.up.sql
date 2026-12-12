-- Admin roles and account disabling.
--
-- Roles are stored per account (keyed by credentials.user_id, the id that ends
-- up in the JWT "sub" claim). Which role names are valid is decided in code
-- (internal/roles), not by a constraint here, so adding a role needs no
-- migration.
CREATE TABLE IF NOT EXISTS account_roles
(
    user_id    VARCHAR(255) NOT NULL,
    role       VARCHAR(64)  NOT NULL,
    granted_at timestamptz  NOT NULL DEFAULT now(),
    granted_by VARCHAR(255),
    PRIMARY KEY (user_id, role)
);

-- A disabled account can no longer sign in or refresh its session.
ALTER TABLE credentials
    ADD COLUMN IF NOT EXISTS disabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS disabled_at timestamptz;

-- The admin account list is ordered newest first.
CREATE INDEX IF NOT EXISTS idx_credentials_created_at ON credentials(created_at);
