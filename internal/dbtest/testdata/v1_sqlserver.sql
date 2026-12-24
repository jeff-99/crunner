IF OBJECT_ID(N'crunner_schema_migrations', N'U') IS NULL CREATE TABLE crunner_schema_migrations (version INT PRIMARY KEY, applied_at DATETIME2(6) NOT NULL);
CREATE TABLE crunner_task_state (
	task_id NVARCHAR(255) NOT NULL PRIMARY KEY,
	tags NVARCHAR(MAX) NULL,
	covered_until DATETIME2(6) NULL,
	run_count BIGINT NOT NULL,
	success_count BIGINT NOT NULL,
	error_count BIGINT NOT NULL,
	last_run_at DATETIME2(6) NULL,
	last_success_at DATETIME2(6) NULL,
	last_error_at DATETIME2(6) NULL,
	last_error NVARCHAR(MAX) NULL,
	updated_at DATETIME2(6) NOT NULL
);
CREATE TABLE crunner_invocations (
	id BIGINT IDENTITY(1,1) PRIMARY KEY,
	task_id NVARCHAR(255) NOT NULL,
	tags NVARCHAR(MAX) NULL,
	window_start DATETIME2(6) NULL,
	window_end DATETIME2(6) NULL,
	expected_at DATETIME2(6) NULL,
	outcome NVARCHAR(MAX) NOT NULL,
	error NVARCHAR(MAX) NULL,
	annotations NVARCHAR(MAX) NULL,
	started_at DATETIME2(6) NULL,
	finished_at DATETIME2(6) NULL,
	skipped_at DATETIME2(6) NULL,
	recorded_at DATETIME2(6) NOT NULL
);
CREATE INDEX crunner_invocations_task_window ON crunner_invocations (task_id, window_start);
