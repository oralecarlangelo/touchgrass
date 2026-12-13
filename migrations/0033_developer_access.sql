CREATE TABLE developer_grants (
 id TEXT PRIMARY KEY, verifier TEXT UNIQUE NOT NULL, spec TEXT NOT NULL,
 expires INTEGER NOT NULL, revoked INTEGER DEFAULT 0 NOT NULL,
 last_used INTEGER DEFAULT 0 NOT NULL, window INTEGER DEFAULT 0 NOT NULL, calls INTEGER DEFAULT 0 NOT NULL
);
CREATE TABLE developer_changes (
 id TEXT PRIMARY KEY, subject_id INTEGER NOT NULL, request_key TEXT NOT NULL,
 spec TEXT NOT NULL, state TEXT NOT NULL, reviewer INTEGER DEFAULT 0 NOT NULL,
 evidence TEXT DEFAULT '' NOT NULL, UNIQUE(subject_id, request_key)
);
CREATE TABLE developer_history (
 id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, entry TEXT NOT NULL
);
CREATE INDEX developer_history_time ON developer_history(ts);

CREATE TRIGGER developer_retire_service AFTER DELETE ON services BEGIN
 UPDATE developer_grants SET revoked=unixepoch()
 WHERE revoked=0 AND OLD.id IN (SELECT value FROM json_each(spec,'$.Services'));
 UPDATE developer_changes SET state='superseded'
 WHERE state IN ('requested','reviewed','applied','verified') AND json_extract(spec,'$.Service')=OLD.id;
END;
