-- The admin audit trail: one row per admin action taken through the API.
--
-- actor_id and target_id are credentials.user_id values (the JWT "sub"); no
-- foreign key, so the trail outlives the accounts it mentions. detail holds
-- the action's extra facts, such as {"role": "admin"} for a role grant.
CREATE TABLE IF NOT EXISTS admin_audit
(
    id        VARCHAR(100) PRIMARY KEY,
    actor_id  VARCHAR(255) NOT NULL,
    action    VARCHAR(64)  NOT NULL,
    target_id VARCHAR(255),
    detail    JSONB        NOT NULL DEFAULT '{}'::jsonb,
    at        timestamptz  NOT NULL DEFAULT now()
);

-- The log is read newest first and paged by (at, id).
CREATE INDEX IF NOT EXISTS idx_admin_audit_at_id ON admin_audit (at DESC, id DESC);
