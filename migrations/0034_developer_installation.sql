CREATE TABLE developer_installation (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    installation TEXT NOT NULL
);
INSERT INTO developer_installation VALUES (1, lower(hex(randomblob(16))));
