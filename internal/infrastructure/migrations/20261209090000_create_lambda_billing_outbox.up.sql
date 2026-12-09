CREATE TABLE IF NOT EXISTS lambda_billing_outbox (
    event_id TEXT PRIMARY KEY,
    payload JSONB NOT NULL,
    delivered BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    delivered_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_lambda_billing_outbox_pending
    ON lambda_billing_outbox (created_at)
    WHERE delivered = FALSE;
