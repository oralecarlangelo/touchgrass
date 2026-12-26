package dbstats

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type stubRunner struct {
	output string
	err    error
	calls  int
	input  string
	name   string
	args   []string
}

func (s *stubRunner) Run(ctx context.Context, name, input string, args ...string) ([]byte, error) {
	s.calls++
	s.input, s.name, s.args = input, name, args

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return []byte(s.output), s.err
}

func TestRedisCollectsAllowlistedAggregateStatistics(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{output: "6\n" +
		"# Clients\r\nconnected_clients:8\r\nblocked_clients:1\r\nclient_recent_max_input_buffer:secret\r\n" +
		"# Memory\r\nused_memory:1024\r\nused_memory_rss:2048\r\nmaxmemory:4096\r\n" +
		"# Stats\r\ntotal_connections_received:50\r\ntotal_commands_processed:500\r\ninstantaneous_ops_per_sec:9\r\nkeyspace_hits:400\r\nkeyspace_misses:20\r\nevicted_keys:3\r\nexpired_keys:5\r\nrejected_connections:1\r\n" +
		"# Persistence\r\nrdb_changes_since_last_save:4\r\nrdb_last_bgsave_status:ok\r\naof_enabled:0\r\n" +
		"# Cpu\r\nused_cpu_sys:1.25\r\nused_cpu_user:2.5\r\n" +
		"# Commandstats\r\ncmdstat_get:calls=10,usec=20,usec_per_call=2\r\ncmdstat_evalsha:calls=3,usec=30,usec_per_call=10\r\ncmdstat_customsecret:calls=2,usec=7,usec_per_call=3.5\r\n" +
		"# Keyspace\r\ndb0:keys=12,expires=4,avg_ttl=60000\r\n"}

	snapshot, err := NewRedis(RedisConfig{Runner: runner, Container: "redis-prod"}).Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Metrics["connected_clients"].Value != 8 || snapshot.Metrics["used_memory"].Value != 1024 {
		t.Fatalf("metrics = %+v", snapshot.Metrics)
	}
	if snapshot.Commands["read"].Calls != 10 || snapshot.Commands["script"].Calls != 3 || snapshot.Commands["other"].Calls != 2 {
		t.Fatalf("commands = %+v", snapshot.Commands)
	}
	if snapshot.Metrics["keyspace_keys"].Value != 12 || snapshot.Metrics["slowlog_length"].Value != 6 {
		t.Fatalf("keyspace/slowlog metrics = %+v", snapshot.Metrics)
	}
	if _, ok := snapshot.Metrics["client_recent_max_input_buffer"]; ok {
		t.Fatal("non-allowlisted client detail was retained")
	}

	checkRedisBatch(t, runner)
}

func checkRedisBatch(t *testing.T, runner *stubRunner) {
	t.Helper()

	const commands = "SLOWLOG LEN\nINFO clients\nINFO memory\nINFO stats\nINFO persistence\n" +
		"INFO cpu\nINFO commandstats\nINFO keyspace\n"
	if runner.calls != 1 || runner.input != commands {
		t.Fatalf("unexpected Redis batch (%d calls): %q", runner.calls, runner.input)
	}

	if runner.name != "docker" || !reflect.DeepEqual(runner.args, []string{"exec", "-i", "redis-prod", "redis-cli", "--raw"}) {
		t.Fatalf("unexpected command: %s %v", runner.name, runner.args)
	}
}

func TestRedisPartialBatch(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{output: "NOPERM secret\n# Clients\nconnected_clients:8\n# Memory\nused_memory:invalid\n" +
		"ERR secret\n# Persistence\n# CPU\n# Commandstats\n# Keyspace\ndb0:keys=5,expires=1\n"}

	snapshot, err := NewRedis(RedisConfig{Runner: runner, Container: "redis"}).Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"redis_memory_invalid", "redis_stats_unavailable", "redis_slowlog_invalid"}
	if !reflect.DeepEqual(snapshot.Errors, want) || snapshot.Metrics["connected_clients"].Value != 8 ||
		snapshot.Metrics["keyspace_keys"].Value != 5 {
		t.Fatalf("unexpected partial snapshot: %+v", snapshot)
	}
}

func TestRedisUnavailable(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{err: errors.New("secret")}

	_, err := NewRedis(RedisConfig{Runner: runner}).Collect(t.Context())
	if err == nil || err.Error() != "redis_unavailable" || runner.calls != 1 {
		t.Fatalf("unexpected failure: %v (%d calls)", err, runner.calls)
	}
}

func TestRedisUnknownCommandsAreBoundedAndDoNotExposeNames(t *testing.T) {
	t.Parallel()

	commands, err := parseRedisCommands("cmdstat_customer_email_lookup:calls=4,usec=8,usec_per_call=2\n")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(commands, map[string]RedisCommandSample{"other": {Calls: 4, Microseconds: 8}}) {
		t.Fatalf("commands = %+v", commands)
	}
	if _, exists := commands["customer_email_lookup"]; exists {
		t.Fatal("raw command name was retained")
	}
}

func TestDirectClients(t *testing.T) {
	t.Parallel()

	runner := &stubRunner{output: "1\n"}

	pg := NewPostgres(PostgresConfig{Runner: runner, Address: "db.internal:5433", User: "observer", Database: "catalog"})
	if pg.command != "psql" || strings.Join(pg.args[:5], " ") != "-w -h db.internal -p 5433" {
		t.Fatalf("unexpected postgres arguments %v", pg.args)
	}

	redis := NewRedis(RedisConfig{Runner: runner, Address: "[::1]:6379", TLS: true})
	if _, err := redis.Collect(t.Context()); err != nil {
		t.Fatal(err)
	}

	if runner.name != "redis-cli" || strings.Join(runner.args, " ") != "--raw -h ::1 -p 6379 --tls" {
		t.Fatal(runner.calls)
	}
}
