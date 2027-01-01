package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// PerformanceSource adds one read-only stream to a registered service. These
// settings are independent of database administration and backup targets.
type PerformanceSource struct {
	ServiceID string
	Engine    string
	Target    string
	User      string
	Database  string
}

const (
	nginxTimingLogsEnv = "TOUCHGRASS_NGINX_TIMING_LOGS"
	httpLogServicesEnv = "TOUCHGRASS_HTTP_LOG_SERVICES"
	postgresSourcesEnv = "TOUCHGRASS_POSTGRES_SOURCES"
	redisSourcesEnv    = "TOUCHGRASS_REDIS_SOURCES"
)

var (
	sourceOwner      = regexp.MustCompile(`^[a-z0-9-]{1,128}$`)
	sourceContainer  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$`)
	sourceIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,62}$`)
)

func loadPerformanceSources(
	getenv func(string) string,
	primary performanceConfig,
	db databaseConfig,
) ([]PerformanceSource, error) {
	const maxSources = 32

	var sources []PerformanceSource

	httpOwners := map[string]bool{primary.serviceID: primary.nginxTimingLog != ""}
	for _, spec := range []struct {
		name, engine, primaryTarget string
		primaryConfigured           bool
	}{
		{httpLogServicesEnv, "http_log", "", false},
		{nginxTimingLogsEnv, "nginx", filepath.Clean(primary.nginxTimingLog), primary.nginxTimingLog != ""},
		{postgresSourcesEnv, "postgres", db.container + "/" + db.dbName, db.container != "" || primary.postgresAddress != ""},
		{redisSourcesEnv, "redis", db.redisContainer, db.redisContainer != "" || primary.redisAddress != ""},
	} {
		raw := strings.TrimSpace(getenv(spec.name))
		if raw == "" {
			continue
		}

		owners := map[string]bool{primary.serviceID: spec.primaryConfigured}
		if spec.engine == "http_log" || spec.engine == "nginx" {
			owners = httpOwners
		}

		targets := map[string]bool{spec.primaryTarget: spec.primaryConfigured}
		for entry := range strings.SplitSeq(raw, ",") {
			source, err := parsePerformanceSource(spec.engine, entry)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", spec.name, err)
			}

			target := source.Target
			if source.Engine == "postgres" {
				target += "/" + source.Database
			}

			if owners[source.ServiceID] || targets[target] {
				return nil, fmt.Errorf("%s: duplicate service or target", spec.name)
			}

			if len(sources) >= maxSources {
				return nil, fmt.Errorf("at most %d additional performance sources are supported", maxSources)
			}

			owners[source.ServiceID], targets[target] = true, true
			sources = append(sources, source)
		}
	}

	return sources, nil
}

func parsePerformanceSource(engine, entry string) (PerformanceSource, error) {
	if engine == "http_log" {
		entry = strings.TrimSpace(entry)
		if !sourceOwner.MatchString(entry) {
			return PerformanceSource{}, errors.New("expected registered service ID")
		}

		return PerformanceSource{ServiceID: entry, Engine: engine, Target: entry}, nil
	}

	owner, target, ok := strings.Cut(strings.TrimSpace(entry), "=")
	if !ok || !sourceOwner.MatchString(owner) || strings.ContainsAny(target, "\n\r\x00") {
		return PerformanceSource{}, errors.New("expected service=target")
	}

	source := PerformanceSource{ServiceID: owner, Engine: engine, Target: target}
	switch engine {
	case "nginx":
		if !filepath.IsAbs(target) || filepath.Clean(target) == "/" {
			return PerformanceSource{}, errors.New("expected absolute timing log path")
		}

		source.Target = filepath.Clean(target)
	case "postgres":
		parts := strings.Split(target, "/")
		if !validPostgresTarget(parts) {
			return PerformanceSource{}, errors.New("expected container/user/database without credentials")
		}

		source.Target, source.User, source.Database = parts[0], parts[1], parts[2]
	case "redis":
		if !sourceContainer.MatchString(target) {
			return PerformanceSource{}, errors.New("expected a container name")
		}
	}

	return source, nil
}

func validPostgresTarget(parts []string) bool {
	return len(parts) == 3 && sourceContainer.MatchString(parts[0]) &&
		sourceIdentifier.MatchString(parts[1]) && sourceIdentifier.MatchString(parts[2])
}
