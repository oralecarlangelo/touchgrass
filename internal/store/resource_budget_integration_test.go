//go:build integration

package store

import (
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestResourceBudget(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := t.Context()

	// Seed more than the bucket cap, all within 24 hours. Dropping the
	// oldest records must leave the newest complete fleet pass intact.
	execAll(t, db,
		`WITH RECURSIVE fleet(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM fleet WHERE i<100)
 INSERT INTO resource_targets(key,target,generation,service,name,last_seen)
 SELECT i, printf('%064x',i),'one','','worker',31000000 FROM fleet`,
		`WITH RECURSIVE minutes(i) AS (VALUES(31000000) UNION ALL SELECT i-1 FROM minutes WHERE i>30998681)
 INSERT INTO resource_buckets
 SELECT key,i,1,15.56,123456789.0,111111111.0,22222222.0,4294967296,10,1.75,1,1,1,1,1
 FROM resource_targets CROSS JOIN minutes`,
	)

	now := time.Unix(31000000*60, 0)
	if err := db.SaveResources(ctx, []model.ResourceSample{{At: now, ID: "extra"}}); err != nil {
		t.Fatal(err)
	}

	var n, latest int
	if err := db.read.QueryRowContext(ctx, `SELECT COUNT(*),SUM(minute=31000000) FROM resource_buckets`).Scan(&n, &latest); err != nil {
		t.Fatal(err)
	}

	if n != 131072 || latest != 101 {
		t.Fatalf("budget rows %d, latest %d", n, latest)
	}

	var pages int64
	if err := db.read.QueryRowContext(ctx, "SELECT page_count*page_size FROM pragma_page_count,pragma_page_size").Scan(&pages); err != nil {
		t.Fatal(err)
	}

	t.Logf("SQLite bytes including base schema and free pages: %d", pages)
}
