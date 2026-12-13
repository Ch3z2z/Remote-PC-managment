CREATE TABLE IF NOT EXISTS users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), username text UNIQUE NOT NULL,
 password_hash text NOT NULL, role text NOT NULL CHECK(role IN ('viewer','operator','admin')),
 active boolean NOT NULL DEFAULT true
);
CREATE TABLE IF NOT EXISTS agents (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), hostname text NOT NULL,
 token_hash text NOT NULL, os_info jsonb NOT NULL DEFAULT '{}', last_seen timestamptz,
 registered_at timestamptz NOT NULL DEFAULT now(), active boolean NOT NULL DEFAULT true,
 protocol_version integer NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS enrollments (
 token_hash text PRIMARY KEY, expires_at timestamptz NOT NULL, used_at timestamptz,
 created_by uuid NOT NULL REFERENCES users(id)
);
CREATE TABLE IF NOT EXISTS groups (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text UNIQUE NOT NULL
);
CREATE TABLE IF NOT EXISTS group_agents (
 group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
 agent_id uuid REFERENCES agents(id) ON DELETE CASCADE, PRIMARY KEY(group_id,agent_id)
);
CREATE TABLE IF NOT EXISTS telemetry (
 agent_id uuid NOT NULL REFERENCES agents(id), bucket timestamptz NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(), cpu double precision NOT NULL,
 ram double precision NOT NULL, disk_total double precision NOT NULL, disk_free double precision NOT NULL,
 PRIMARY KEY(agent_id,bucket)
);
CREATE TABLE IF NOT EXISTS jobs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), created_by uuid NOT NULL REFERENCES users(id),
 kind text NOT NULL CHECK(kind IN ('collect_telemetry','inventory_summary','health_check')),
 run_at timestamptz NOT NULL DEFAULT now(), created_at timestamptz NOT NULL DEFAULT now(),
 idempotency_key text NOT NULL, request_hash text NOT NULL, UNIQUE(created_by,idempotency_key)
);
CREATE TABLE IF NOT EXISTS job_targets (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), job_id uuid NOT NULL REFERENCES jobs(id),
 agent_id uuid NOT NULL REFERENCES agents(id), state text NOT NULL DEFAULT 'queued'
 CHECK(state IN ('queued','leased','running','succeeded','failed','timed_out','cancelled')),
 lease_id uuid, lease_until timestamptz, attempt integer NOT NULL DEFAULT 0,
 result jsonb, updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(job_id,agent_id)
);
CREATE INDEX IF NOT EXISTS job_target_queue ON job_targets(agent_id,state,updated_at);
CREATE INDEX IF NOT EXISTS job_target_expiry ON job_targets(lease_until) WHERE state IN ('leased','running');
CREATE TABLE IF NOT EXISTS job_history (
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, target_id uuid NOT NULL REFERENCES job_targets(id),
 state text NOT NULL, changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS audit_log (
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, actor text NOT NULL, action text NOT NULL,
 target text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS telemetry_time ON telemetry(received_at);
