package dbstats

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const defaultSourceTimeout = 5 * time.Second

// PostgresConfig wires a fixed-query PostgreSQL collector.
type PostgresConfig struct {
	DatabaseOnly bool
	Runner       Runner
	Container    string
	Address      string
	User         string
	Database     string
	Timeout      time.Duration
}

// Postgres collects privacy-safe PostgreSQL aggregate statistics.
type Postgres struct {
	queries []postgresQuery
	runner  Runner
	command string
	args    []string
	timeout time.Duration
}

type postgresQuery struct {
	category string
	query    string
	required bool
}

var postgresMetricQueries = []postgresQuery{
	{category: "database", required: true, query: `/* touchgrass:database */ SELECT metric, value FROM (SELECT 'xact_commit' metric, xact_commit::numeric value FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'xact_rollback', xact_rollback FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'blks_read', blks_read FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'blks_hit', blks_hit FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'temp_files', temp_files FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'temp_bytes', temp_bytes FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'deadlocks', deadlocks FROM pg_stat_database WHERE datname=current_database() UNION ALL SELECT 'stats_reset_epoch', COALESCE(EXTRACT(EPOCH FROM stats_reset),0) FROM pg_stat_database WHERE datname=current_database()) bounded`},
	{category: "activity", query: `/* touchgrass:activity */ SELECT metric, value FROM (SELECT 'connections_total' metric, count(*)::numeric value FROM pg_stat_activity UNION ALL SELECT 'connections_active', count(*) FROM pg_stat_activity WHERE state='active' UNION ALL SELECT 'connections_waiting', count(*) FROM pg_stat_activity WHERE wait_event IS NOT NULL UNION ALL SELECT 'connections_idle_in_transaction', count(*) FROM pg_stat_activity WHERE state='idle in transaction' UNION ALL SELECT 'max_connections', setting::numeric FROM pg_settings WHERE name='max_connections') bounded`},
	{category: "tables", query: `/* touchgrass:tables */ SELECT metric, value FROM (SELECT 'table_seq_scan' metric, COALESCE(sum(seq_scan),0)::numeric value FROM pg_stat_user_tables UNION ALL SELECT 'table_idx_scan', COALESCE(sum(idx_scan),0) FROM pg_stat_user_tables UNION ALL SELECT 'live_tuples', COALESCE(sum(n_live_tup),0) FROM pg_stat_user_tables UNION ALL SELECT 'dead_tuples', COALESCE(sum(n_dead_tup),0) FROM pg_stat_user_tables) bounded`},
	{category: "indexes", query: `/* touchgrass:indexes */ SELECT metric, value FROM (SELECT 'index_scans' metric, COALESCE(sum(idx_scan),0)::numeric value FROM pg_stat_user_indexes UNION ALL SELECT 'index_tuples_read', COALESCE(sum(idx_tup_read),0) FROM pg_stat_user_indexes UNION ALL SELECT 'index_tuples_fetched', COALESCE(sum(idx_tup_fetch),0) FROM pg_stat_user_indexes) bounded`},
	{category: "bgwriter", query: `/* touchgrass:bgwriter */ SELECT metric, value FROM (SELECT 'checkpoints_timed' metric, checkpoints_timed::numeric value FROM pg_stat_bgwriter UNION ALL SELECT 'checkpoints_requested', checkpoints_req FROM pg_stat_bgwriter UNION ALL SELECT 'buffers_checkpoint', buffers_checkpoint FROM pg_stat_bgwriter UNION ALL SELECT 'buffers_clean', buffers_clean FROM pg_stat_bgwriter UNION ALL SELECT 'buffers_backend', buffers_backend FROM pg_stat_bgwriter) bounded`},
	{category: "wal", query: `/* touchgrass:wal */ SELECT metric, value FROM (SELECT 'wal_records' metric, wal_records::numeric value FROM pg_stat_wal UNION ALL SELECT 'wal_fpi', wal_fpi FROM pg_stat_wal UNION ALL SELECT 'wal_bytes', wal_bytes FROM pg_stat_wal) bounded`},
}

// Skip query text at the source. The extension is cluster-wide, and multiple
// roles can contribute to the same per-database fingerprint.
const postgresStatementsQuery = `/* touchgrass:statements */
SELECT queryid, sum(calls), sum(total_exec_time), sum(rows),
       sum(shared_blks_hit), sum(shared_blks_read), sum(temp_blks_read), sum(temp_blks_written)
FROM pg_stat_statements(false)
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
  AND queryid IS NOT NULL
GROUP BY queryid
ORDER BY sum(total_exec_time) DESC LIMIT 50`

const postgresStatementsSetupQuery = `/* touchgrass:statements_setup */ SELECT CASE
	WHEN NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname='pg_stat_statements') THEN 'extension_missing'
	WHEN position('pg_stat_statements' in current_setting('shared_preload_libraries', true)) = 0 THEN 'preload_required'
	ELSE 'unavailable' END`

var postgresCumulative = map[string]bool{
	"xact_commit": true, "xact_rollback": true, "blks_read": true, "blks_hit": true,
	"temp_files": true, "temp_bytes": true, "deadlocks": true, "table_seq_scan": true,
	"table_idx_scan": true, "index_scans": true, "index_tuples_read": true,
	"index_tuples_fetched": true, "checkpoints_timed": true, "checkpoints_requested": true,
	"buffers_checkpoint": true, "buffers_clean": true, "buffers_backend": true,
	"wal_records": true, "wal_fpi": true, "wal_bytes": true,
}

// NewPostgres builds a PostgreSQL collector. Configuration values are passed
// as individual arguments and never through a shell.
func NewPostgres(cfg PostgresConfig) *Postgres {
	runner := cfg.Runner
	if runner == nil {
		runner = NewCommandRunner()
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultSourceTimeout
	}

	command, args := "docker", []string{"exec", "-i", cfg.Container, "psql"}
	if cfg.Address != "" {
		host, port, _ := net.SplitHostPort(cfg.Address) // Validated at startup.
		command, args = "psql", []string{"-w", "-h", host, "-p", port}
	}

	args = append(args, "-X", "-q", "-A", "-t", "-F", "\t", "-U", cfg.User, "-d", cfg.Database, "-f", "-")

	queries := postgresMetricQueries
	if cfg.DatabaseOnly {
		queries = databaseMetricQueries()
	}

	return &Postgres{runner: runner, timeout: timeout, command: command, args: args, queries: queries}
}

// Shared servers have cluster-wide WAL and writer statistics. Exclude those
// signals and scope activity to the selected database, excluding the probe.
func databaseMetricQueries() []postgresQuery {
	queries := make([]postgresQuery, 0, len(postgresMetricQueries))
	for _, query := range postgresMetricQueries {
		switch query.category {
		case "bgwriter", "wal":
			continue
		case "activity":
			query.query = `/* touchgrass:activity */
WITH clients AS (
 SELECT state, wait_event FROM pg_stat_activity
 WHERE datname = current_database() AND pid <> pg_backend_pid()
)
SELECT 'connections_total', count(*) FROM clients
UNION ALL SELECT 'connections_active', count(*) FROM clients WHERE state='active'
UNION ALL SELECT 'connections_waiting', count(*) FROM clients WHERE wait_event IS NOT NULL
UNION ALL SELECT 'connections_idle_in_transaction', count(*) FROM clients WHERE state='idle in transaction'
UNION ALL SELECT 'max_connections', setting::numeric FROM pg_settings WHERE name='max_connections'`
		}

		queries = append(queries, query)
	}

	return queries
}

// Collect reads all supported aggregate views. Optional view failures are
// reduced to safe categories and do not discard healthy metrics.
func (p *Postgres) Collect(ctx context.Context) (model.PostgresSnapshot, error) {
	snapshot := model.PostgresSnapshot{SampledAt: time.Now().UTC(), Metrics: map[string]model.NumericSample{}, Statements: map[string]model.PostgresStatementSnapshot{}}

	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	raw, err := p.runner.Run(ctx, p.command, postgresBatch(p.queries), p.args...)
	if err != nil {
		return snapshot, errors.New("postgres_database_unavailable")
	}

	results := postgresResults(string(raw))
	for _, query := range p.queries {
		output := results[query.category]
		if output == "" {
			if query.required {
				return snapshot, fmt.Errorf("postgres_%s_unavailable", query.category)
			}
			snapshot.Errors = append(snapshot.Errors, "postgres_"+query.category+"_unavailable")
			continue
		}

		metrics, err := parsePostgresMetrics(output)
		if err != nil {
			if query.required {
				return snapshot, fmt.Errorf("postgres_%s_invalid", query.category)
			}
			snapshot.Errors = append(snapshot.Errors, "postgres_"+query.category+"_invalid")
			continue
		}
		for name, value := range metrics {
			snapshot.Metrics[name] = model.NumericSample{Value: value, Cumulative: postgresCumulative[name]}
		}
	}

	output, ok := results["statements"]
	if !ok {
		snapshot.Errors = append(snapshot.Errors, statementsErrorCategory(results["statements_setup"]))
		return snapshot, nil
	}

	statements, parseErr := parsePostgresStatements(output)
	if parseErr != nil {
		snapshot.Errors = append(snapshot.Errors, "postgres_statements_invalid")
		return snapshot, nil
	}

	snapshot.Statements = statements

	return snapshot, nil
}

// Each query runs in its own transaction. psql continues after an unavailable
// optional view and reports its status without copying stderr into the result.
func postgresBatch(queries []postgresQuery) string {
	var batch strings.Builder
	for _, query := range queries {
		batch.WriteString(query.query + ";\n\\echo tg_" + query.category + " :ERROR\n")
	}

	batch.WriteString(postgresStatementsQuery + ";\n\\echo tg_statements :ERROR\n")
	batch.WriteString("\\if :ERROR\n" + postgresStatementsSetupQuery + ";\n\\echo tg_statements_setup :ERROR\n\\endif\n")

	return batch.String()
}

// Only a successful end marker commits a result, including a valid empty
// pg_stat_statements result. Discard rows from failed or truncated queries.
func postgresResults(raw string) map[string]string {
	results := map[string]string{}

	var rows strings.Builder

	for line := range strings.SplitSeq(raw, "\n") {
		marker, found := strings.CutPrefix(line, "tg_")
		if !found {
			rows.WriteString(line + "\n")
			continue
		}

		if category, ok := strings.CutSuffix(marker, " false"); ok {
			results[category] = rows.String()
		}

		rows.Reset()
	}

	return results
}

func statementsErrorCategory(output string) string {
	switch strings.TrimSpace(output) {
	case "extension_missing":
		return "postgres_statements_extension_missing"
	case "preload_required":
		return "postgres_statements_preload_required"
	default:
		return "postgres_statements_unavailable"
	}
}

func parsePostgresMetrics(raw string) (map[string]float64, error) {
	metrics := map[string]float64{}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 2 || (!postgresCumulative[parts[0]] && !postgresGauge(parts[0])) {
			return nil, errors.New("invalid bounded postgres metric")
		}
		value, err := strconv.ParseFloat(parts[1], 64)
		if err != nil {
			return nil, errors.New("invalid postgres numeric value")
		}
		metrics[parts[0]] = value
	}
	return metrics, nil
}

func postgresGauge(name string) bool {
	switch name {
	case "stats_reset_epoch", "connections_total", "connections_active", "connections_waiting", "connections_idle_in_transaction", "max_connections", "live_tuples", "dead_tuples":
		return true
	default:
		return false
	}
}

func parsePostgresStatements(raw string) (map[string]model.PostgresStatementSnapshot, error) {
	statements := map[string]model.PostgresStatementSnapshot{}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 8 {
			return nil, errors.New("invalid bounded postgres statement")
		}

		if _, err := strconv.ParseInt(parts[0], 10, 64); err != nil {
			return nil, errors.New("invalid postgres statement identifier")
		}

		values := make([]float64, 7)
		for index := range values {
			value, err := strconv.ParseFloat(parts[index+1], 64)
			if err != nil {
				return nil, errors.New("invalid postgres statement numeric value")
			}
			values[index] = value
		}
		statements[parts[0]] = model.PostgresStatementSnapshot{Calls: values[0], TotalExecMS: values[1], Rows: values[2], SharedBlocksHit: values[3], SharedBlocksRead: values[4], TempBlocksRead: values[5], TempBlocksWritten: values[6]}
	}
	return statements, nil
}
