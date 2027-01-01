package config

import (
	"strings"
	"testing"
)

func TestAdditionalPerformanceSources(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		adminPasswordEnvVar: testAdminPassword,
		nginxTimingLogsEnv:  "orders=/logs/orders.jsonl,shop=/logs/shop.jsonl",
		postgresSourcesEnv:  "orders=pg/reader/orders,shop=pg/reader/shop",
		redisSourcesEnv:     "orders=cache-1",
		httpLogServicesEnv:  "inventory,billing",
	}

	cfg, err := load(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}

	if len(cfg.PerformanceSources) != 7 || cfg.PerformanceServiceID != "" ||
		cfg.PostgresContainer != "" || cfg.RedisContainer != "" {
		t.Fatal("unexpected native streams or changed administration target")
	}
}

func TestInvalidPerformanceSources(t *testing.T) {
	t.Parallel()

	const owner = "orders"

	for name, env := range map[string]map[string]string{
		"duplicate owner":   {nginxTimingLogsEnv: "orders=/log/a,orders=/log/b"},
		"duplicate target":  {nginxTimingLogsEnv: "orders=/log/a,shop=/log/./a"},
		"mixed HTTP":        {nginxTimingLogsEnv: "orders=/log/a", httpLogServicesEnv: owner},
		"legacy collision":  {httpLogServicesEnv: owner, nginxTimingLogEnvVar: "/log/a", performanceServiceIDEnvVar: owner},
		"invalid path":      {nginxTimingLogsEnv: "orders=relative"},
		"bad identifier":    {postgresSourcesEnv: "orders=pg/user/password=redacted"},
		"database repeated": {postgresSourcesEnv: "orders=pg/user/orders,shop=pg/user2/orders"},
		"cache repeated":    {redisSourcesEnv: "orders=cache,shop=cache"},
		"flag":              {redisSourcesEnv: "orders=--help"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			env[adminPasswordEnvVar] = testAdminPassword

			_, err := load(func(key string) string { return env[key] })
			if err == nil || strings.Contains(err.Error(), "redacted") {
				t.Fatalf("expected safe validation failure, got %v", err)
			}
		})
	}
}
