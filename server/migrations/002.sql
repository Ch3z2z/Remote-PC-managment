CREATE TABLE IF NOT EXISTS alerts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), agent_id uuid NOT NULL REFERENCES agents(id),
 metric text NOT NULL, value double precision NOT NULL, threshold double precision NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), acknowledged_at timestamptz, acknowledged_by uuid REFERENCES users(id)
);
CREATE INDEX IF NOT EXISTS alerts_recent ON alerts(created_at DESC);
CREATE TABLE IF NOT EXISTS job_templates (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text UNIQUE NOT NULL, kind text NOT NULL CHECK(kind IN ('collect_telemetry','inventory_summary','health_check')),
 created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now()
);
