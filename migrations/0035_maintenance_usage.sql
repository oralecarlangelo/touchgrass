-- Keep the same logical charges used by maintenance, including SQLite's
-- length(TEXT) semantics. Before the first sweep these are signed deltas:
-- a row present at migration time may be deleted before it is counted.
CREATE TABLE maintenance_usage (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    log_bytes INTEGER NOT NULL DEFAULT 0,
    event_rows INTEGER NOT NULL DEFAULT 0,
    ready INTEGER NOT NULL DEFAULT 0 CHECK (ready IN (0, 1))
);
INSERT INTO maintenance_usage (singleton) VALUES (1);

CREATE TRIGGER maintenance_log_lines_insert AFTER INSERT ON log_lines BEGIN
    UPDATE maintenance_usage SET log_bytes = log_bytes
        + length(NEW.line) + length(NEW.container) + length(NEW.stream) + length(NEW.service_id) + length(NEW.ts);
END;
CREATE TRIGGER maintenance_log_lines_delete AFTER DELETE ON log_lines BEGIN
    UPDATE maintenance_usage SET log_bytes = log_bytes
        - length(OLD.line) - length(OLD.container) - length(OLD.stream) - length(OLD.service_id) - length(OLD.ts);
END;
CREATE TRIGGER maintenance_log_lines_update
AFTER UPDATE OF line, container, stream, service_id, ts ON log_lines BEGIN
    UPDATE maintenance_usage SET log_bytes = log_bytes
        - length(OLD.line) - length(OLD.container) - length(OLD.stream) - length(OLD.service_id) - length(OLD.ts)
        + length(NEW.line) + length(NEW.container) + length(NEW.stream) + length(NEW.service_id) + length(NEW.ts);
END;

CREATE TRIGGER maintenance_sdk_logs_insert AFTER INSERT ON sdk_logs BEGIN
    UPDATE maintenance_usage SET log_bytes = log_bytes
        + length(NEW.message) + length(NEW.attributes) + length(NEW.service_id) + length(NEW.ts);
END;
CREATE TRIGGER maintenance_sdk_logs_delete AFTER DELETE ON sdk_logs BEGIN
    UPDATE maintenance_usage SET log_bytes = log_bytes
        - length(OLD.message) - length(OLD.attributes) - length(OLD.service_id) - length(OLD.ts);
END;
CREATE TRIGGER maintenance_sdk_logs_update
AFTER UPDATE OF message, attributes, service_id, ts ON sdk_logs BEGIN
    UPDATE maintenance_usage SET log_bytes = log_bytes
        - length(OLD.message) - length(OLD.attributes) - length(OLD.service_id) - length(OLD.ts)
        + length(NEW.message) + length(NEW.attributes) + length(NEW.service_id) + length(NEW.ts);
END;

-- Event updates and ON CONFLICT DO NOTHING replays leave the count unchanged.
CREATE TRIGGER maintenance_events_insert AFTER INSERT ON container_events BEGIN
    UPDATE maintenance_usage SET event_rows = event_rows + 1;
END;
CREATE TRIGGER maintenance_events_delete AFTER DELETE ON container_events BEGIN
    UPDATE maintenance_usage SET event_rows = event_rows - 1;
END;
