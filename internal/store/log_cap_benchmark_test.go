package store

import "testing"

// Reproduce one poll's check against a populated covering index. No FTS,
// writes or migrations are part of the timed region.
func BenchmarkLogCapCheck(b *testing.B) {
	db, err := Open(":memory:")
	if err != nil {
		b.Fatal(err)
	}

	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Error(err)
		}
	})

	const fixture = `CREATE TABLE log_lines (id INTEGER PRIMARY KEY, service_id TEXT NOT NULL);
		CREATE INDEX service_rows ON log_lines(service_id, id);
		WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x < 250000)
		INSERT INTO log_lines (service_id) SELECT 'app' FROM seq`
	if _, err := db.sql.ExecContext(b.Context(), fixture); err != nil {
		b.Fatal(err)
	}

	logs := NewLogStore(db)
	for b.Loop() {
		removed, err := logs.TrimBeyondCap(b.Context(), "app", 3000000)
		if err != nil || removed != 0 {
			b.Fatalf("cap check removed %d rows: %v", removed, err)
		}
	}
}
