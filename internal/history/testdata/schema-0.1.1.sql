CREATE TABLE IF NOT EXISTS devices (
	id          TEXT PRIMARY KEY,
	platform    TEXT NOT NULL DEFAULT '',
	name        TEXT NOT NULL DEFAULT '',
	model       TEXT NOT NULL DEFAULT '',
	os_version  TEXT NOT NULL DEFAULT '',
	backend     TEXT NOT NULL DEFAULT '',
	pairing_ref TEXT NOT NULL DEFAULT '',
	last_seen   INTEGER NOT NULL DEFAULT 0,
	connection  TEXT NOT NULL DEFAULT '',
	virtual     INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agents (
	name        TEXT PRIMARY KEY,
	client      TEXT NOT NULL DEFAULT '',
	token_hash  TEXT NOT NULL DEFAULT '',
	scope       TEXT NOT NULL DEFAULT '',
	mode        TEXT NOT NULL DEFAULT '',
	approved_at INTEGER NOT NULL DEFAULT 0,
	created_at  INTEGER NOT NULL DEFAULT 0,
	last_seen   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	agent      TEXT NOT NULL DEFAULT '',
	devices    TEXT NOT NULL DEFAULT '[]',
	started_at INTEGER NOT NULL,
	ended_at   INTEGER NOT NULL DEFAULT 0,
	end_reason TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS tasks (
	id             TEXT PRIMARY KEY,
	session_id     TEXT NOT NULL DEFAULT '',
	device_id      TEXT NOT NULL DEFAULT '',
	device_name    TEXT NOT NULL DEFAULT '',
	agent          TEXT NOT NULL DEFAULT '',
	title          TEXT NOT NULL DEFAULT '',
	state          TEXT NOT NULL DEFAULT '',
	outcome        TEXT NOT NULL DEFAULT '',
	summary        TEXT NOT NULL DEFAULT '',
	mode           TEXT NOT NULL DEFAULT '',
	started_at     INTEGER NOT NULL,
	ended_at       INTEGER NOT NULL DEFAULT 0,
	step_count     INTEGER NOT NULL DEFAULT 0,
	approval_count INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS tasks_started ON tasks(started_at);
CREATE TABLE IF NOT EXISTS steps (
	task_id      TEXT NOT NULL,
	idx          INTEGER NOT NULL,
	tool         TEXT NOT NULL DEFAULT '',
	args         TEXT NOT NULL DEFAULT '{}',
	intent       TEXT NOT NULL DEFAULT '',
	text         TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL DEFAULT '',
	started_at   INTEGER NOT NULL,
	elapsed_ms   INTEGER NOT NULL DEFAULT 0,
	before_media TEXT NOT NULL DEFAULT '',
	after_media  TEXT NOT NULL DEFAULT '',
	screen_text  TEXT NOT NULL DEFAULT '',
	target_x     INTEGER NOT NULL DEFAULT 0,
	target_y     INTEGER NOT NULL DEFAULT 0,
	target_w     INTEGER NOT NULL DEFAULT 0,
	target_h     INTEGER NOT NULL DEFAULT 0,
	point_x      INTEGER NOT NULL DEFAULT 0,
	point_y      INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (task_id, idx)
);
CREATE TABLE IF NOT EXISTS approvals (
	id         TEXT PRIMARY KEY,
	task_id    TEXT NOT NULL DEFAULT '',
	step_idx   INTEGER NOT NULL DEFAULT -1,
	kind       TEXT NOT NULL DEFAULT '',
	rule       TEXT NOT NULL DEFAULT '',
	title      TEXT NOT NULL DEFAULT '',
	decision   TEXT NOT NULL DEFAULT '',
	note       TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	decided_at INTEGER NOT NULL DEFAULT 0,
	waited_ms  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS approvals_task ON approvals(task_id);
CREATE TABLE IF NOT EXISTS media (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	path       TEXT NOT NULL,
	size       INTEGER NOT NULL DEFAULT 0,
	hash       TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS recordings (
	task_id    TEXT NOT NULL,
	started    INTEGER NOT NULL,
	path       TEXT NOT NULL,
	origin_at  INTEGER NOT NULL,
	length_ms  INTEGER NOT NULL DEFAULT 0,
	codec      TEXT NOT NULL DEFAULT '',
	width      INTEGER NOT NULL DEFAULT 0,
	height     INTEGER NOT NULL DEFAULT 0,
	size       INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (task_id, started)
);
CREATE TABLE IF NOT EXISTS device_settings (
	device_id  TEXT PRIMARY KEY,
	background INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS device_connections (
	device_id TEXT PRIMARY KEY,
	way       TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS removed_devices (
	device_id  TEXT PRIMARY KEY,
	removed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS paused_devices (
	device_id TEXT PRIMARY KEY,
	paused_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS recording_removals (
	path TEXT PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS traffic_devices (
	device_id TEXT PRIMARY KEY,
	on_at     INTEGER NOT NULL DEFAULT 0,
	route     INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS traffic_blocklist (
	device_id TEXT NOT NULL,
	host      TEXT NOT NULL,
	PRIMARY KEY (device_id, host)
);

CREATE TABLE IF NOT EXISTS traffic_routes (
	device_id TEXT PRIMARY KEY,
	prev      TEXT NOT NULL DEFAULT '',
	port      INTEGER NOT NULL DEFAULT 0,
	routed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS device_groups (
	id      TEXT PRIMARY KEY,
	name    TEXT NOT NULL UNIQUE,
	created INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS device_group_members (
	group_id  TEXT NOT NULL,
	device_id TEXT NOT NULL,
	PRIMARY KEY (group_id, device_id)
);
CREATE TABLE IF NOT EXISTS device_tags (
	device_id TEXT NOT NULL,
	tag       TEXT NOT NULL,
	PRIMARY KEY (device_id, tag)
);
