CREATE TABLE IF NOT EXISTS crunner_schema_migrations (version INTEGER PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL);
CREATE TABLE crunner_task_state (
	task_id TEXT NOT NULL PRIMARY KEY,
	tags TEXT NULL,
	covered_until TIMESTAMPTZ NULL,
	run_count BIGINT NOT NULL,
	success_count BIGINT NOT NULL,
	error_count BIGINT NOT NULL,
	last_run_at TIMESTAMPTZ NULL,
	last_success_at TIMESTAMPTZ NULL,
	last_error_at TIMESTAMPTZ NULL,
	last_error TEXT NULL,
	updated_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE crunner_invocations (
	id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	task_id TEXT NOT NULL,
	tags TEXT NULL,
	window_start TIMESTAMPTZ NULL,
	window_end TIMESTAMPTZ NULL,
	expected_at TIMESTAMPTZ NULL,
	outcome TEXT NOT NULL,
	error TEXT NULL,
	annotations TEXT NULL,
	started_at TIMESTAMPTZ NULL,
	finished_at TIMESTAMPTZ NULL,
	skipped_at TIMESTAMPTZ NULL,
	recorded_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX crunner_invocations_task_window ON crunner_invocations (task_id, window_start);
