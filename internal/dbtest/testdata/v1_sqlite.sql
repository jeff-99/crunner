CREATE TABLE IF NOT EXISTS crunner_schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL);
CREATE TABLE crunner_task_state (
	task_id TEXT NOT NULL PRIMARY KEY,
	tags TEXT NULL,
	covered_until TEXT NULL,
	run_count INTEGER NOT NULL,
	success_count INTEGER NOT NULL,
	error_count INTEGER NOT NULL,
	last_run_at TEXT NULL,
	last_success_at TEXT NULL,
	last_error_at TEXT NULL,
	last_error TEXT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE crunner_invocations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id TEXT NOT NULL,
	tags TEXT NULL,
	window_start TEXT NULL,
	window_end TEXT NULL,
	expected_at TEXT NULL,
	outcome TEXT NOT NULL,
	error TEXT NULL,
	annotations TEXT NULL,
	started_at TEXT NULL,
	finished_at TEXT NULL,
	skipped_at TEXT NULL,
	recorded_at TEXT NOT NULL
);
CREATE INDEX crunner_invocations_task_window ON crunner_invocations (task_id, window_start);
