-- Timed high-risk Break-Glass Emergency Mode columns on claude_host_policies.
-- Strictly idempotent; break-glass always defaults to disabled with NULL expiry.

ALTER TABLE claude_host_policies
    ADD COLUMN IF NOT EXISTS break_glass_enabled    BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS break_glass_expires_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS break_glass_reason     TEXT NOT NULL DEFAULT '';
