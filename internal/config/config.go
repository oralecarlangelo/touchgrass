// Package config parses touchgrass environment configuration.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAddr                          = "127.0.0.1:8080"
	defaultDB                            = "./touchgrass.db"
	defaultEnv                           = "prod"
	defaultMetricsInterval               = "30s"
	defaultInventoryInterval             = "2m"
	defaultInventoryWorkers              = "2"
	defaultSecurityProcessInterval       = "2m"
	defaultSecurityWorkers               = "2"
	defaultSecurityDiffInterval          = "0"
	defaultRetentionMetrics              = "168h"
	defaultRetentionNotifications        = "720h"
	defaultRetentionDeploys              = "8760h"
	defaultWatchInterval                 = "5s"
	defaultCutoverTimeout                = "10m"
	defaultRetentionErrors               = "720h"
	defaultMaxOccurrences                = "10000"
	defaultRetentionLogs                 = "720h"
	defaultMaxLogLines                   = "3000000"
	defaultLogPollInterval               = "5s"
	defaultRetentionSDKLogs              = "30"
	defaultPostgresUser                  = "postgres"
	defaultPostgresDB                    = "postgres"
	defaultBackupDir                     = "./backups"
	defaultBackupKeep                    = "14"
	defaultBackupInterval                = "24h"
	defaultScriptsDir                    = "scripts"
	defaultMaintenanceInterval           = "5m"
	defaultSQLiteMaxBytes                = "4294967296"
	defaultSQLiteBackupDir               = "./backups/sqlite"
	defaultSQLiteBackupKeep              = "14"
	defaultBuildCacheBudgetBytes         = "10737418240"
	defaultRetentionPerformance          = "168h"
	defaultRetentionPerfHourly           = "720h"
	defaultPerformanceInterval           = "30s"
	defaultSecurityEventInterval         = "5s"
	defaultRetentionSecurityObservations = "24h"
	defaultRetentionContainerEvents      = "2160h"
	defaultRetentionSecurityFindings     = "8760h"
	defaultHostRoot                      = "/"
	addrEnvVar                           = "TOUCHGRASS_ADDR"
	dbEnvVar                             = "TOUCHGRASS_DB"
	envEnvVar                            = "APP_ENV"
	hostRootEnvVar                       = "TOUCHGRASS_HOST_ROOT"
	metricsIntervalEnvVar                = "TOUCHGRASS_METRICS_INTERVAL"
	inventoryIntervalEnvVar              = "TOUCHGRASS_INVENTORY_INTERVAL"
	inventoryWorkersEnvVar               = "TOUCHGRASS_INVENTORY_WORKERS"
	securityProcessIntervalEnvVar        = "TOUCHGRASS_SECURITY_PROCESS_INTERVAL"
	securityWorkersEnvVar                = "TOUCHGRASS_SECURITY_WORKERS"
	securityDiffIntervalEnvVar           = "TOUCHGRASS_SECURITY_DIFF_INTERVAL"
	retentionMetricsEnvVar               = "TOUCHGRASS_RETENTION_METRICS"
	retentionNotificationsEnvVar         = "TOUCHGRASS_RETENTION_NOTIFICATIONS"
	retentionDeploysEnvVar               = "TOUCHGRASS_RETENTION_DEPLOYS"
	adminPasswordEnvVar                  = "TOUCHGRASS_ADMIN_PASSWORD"
	envKeyFileEnvVar                     = "TOUCHGRASS_ENV_KEY_FILE"
	envKeyEnvVar                         = "TOUCHGRASS_ENV_KEY"
	cookieSecureEnvVar                   = "TOUCHGRASS_COOKIE_SECURE"
	watchIntervalEnvVar                  = "TOUCHGRASS_WATCH_INTERVAL"
	cutoverTimeoutEnvVar                 = "TOUCHGRASS_CUTOVER_TIMEOUT"
	retentionErrorsEnvVar                = "TOUCHGRASS_RETENTION_ERRORS"
	maxOccurrencesEnvVar                 = "TOUCHGRASS_INGEST_MAX_OCCURRENCES"
	retentionLogsEnvVar                  = "TOUCHGRASS_RETENTION_LOGS"
	maxLogLinesEnvVar                    = "TOUCHGRASS_LOGS_MAX_LINES"
	logPollIntervalEnvVar                = "TOUCHGRASS_LOG_POLL_INTERVAL"
	retentionSDKLogsEnvVar               = "TOUCHGRASS_RETENTION_SDK_LOGS"
	postgresContainerEnvVar              = "TOUCHGRASS_POSTGRES_CONTAINER"
	postgresUserEnvVar                   = "TOUCHGRASS_POSTGRES_USER"
	postgresDBEnvVar                     = "TOUCHGRASS_POSTGRES_DB"
	backupDirEnvVar                      = "TOUCHGRASS_DB_BACKUP_DIR"
	backupKeepEnvVar                     = "TOUCHGRASS_DB_BACKUP_KEEP"
	backupIntervalEnvVar                 = "TOUCHGRASS_DB_BACKUP_INTERVAL"
	redisContainerEnvVar                 = "TOUCHGRASS_REDIS_CONTAINER"
	scriptsDirEnvVar                     = "TOUCHGRASS_SCRIPTS_DIR"
	maintenanceIntervalEnvVar            = "TOUCHGRASS_MAINTENANCE_INTERVAL"
	sqliteMaxBytesEnvVar                 = "TOUCHGRASS_SQLITE_MAX_BYTES"
	sqliteBackupDirEnvVar                = "TOUCHGRASS_SQLITE_BACKUP_DIR"
	sqliteBackupKeepEnvVar               = "TOUCHGRASS_SQLITE_BACKUP_KEEP"
	sqliteBackupCompressEnvVar           = "TOUCHGRASS_SQLITE_BACKUP_COMPRESS"
	deployGuardEnvVar                    = "TOUCHGRASS_DEPLOY_GUARD"
	buildCacheBudgetEnvVar               = "TOUCHGRASS_BUILD_CACHE_BUDGET_BYTES"
	retentionPerformanceEnvVar           = "TOUCHGRASS_RETENTION_PERFORMANCE"
	retentionPerformanceHourlyEnvVar     = "TOUCHGRASS_RETENTION_PERFORMANCE_HOURLY"
	routeLabelsEnvVar                    = "TOUCHGRASS_ROUTE_LABELS"
	nginxTimingLogEnvVar                 = "TOUCHGRASS_NGINX_TIMING_LOG"
	performanceServiceIDEnvVar           = "TOUCHGRASS_PERFORMANCE_SERVICE_ID"
	performanceIntervalEnvVar            = "TOUCHGRASS_PERFORMANCE_INTERVAL"
	securityEventLogEnvVar               = "TOUCHGRASS_SECURITY_EVENT_LOG"
	securityEventServiceIDEnvVar         = "TOUCHGRASS_SECURITY_EVENT_SERVICE_ID"
	securityEventIntervalEnvVar          = "TOUCHGRASS_SECURITY_EVENT_INTERVAL"
	retentionSecurityObservationsEnvVar  = "TOUCHGRASS_RETENTION_SECURITY_OBSERVATIONS"
	retentionContainerEventsEnvVar       = "TOUCHGRASS_RETENTION_CONTAINER_EVENTS"
	retentionSecurityFindingsEnvVar      = "TOUCHGRASS_RETENTION_SECURITY_FINDINGS"
	envDev                               = "dev"
	envProd                              = "prod"
)

// Config is the validated touchgrass runtime configuration.
type Config struct {
	Diagnostics Diagnostics
	// Addr is the TCP address the HTTP server listens on.
	Addr string
	// DB is the SQLite file path, or :memory: for tests.
	DB string
	// Env is dev (Vite proxy) or prod (embedded UI).
	Env string
	// HostRoot is the host filesystem root used for disk reporting.
	HostRoot             string
	DisableDockerPolling bool
	// MetricsInterval paces metric sampling.
	MetricsInterval time.Duration
	// InventoryInterval paces authoritative all-state reconciliation.
	InventoryInterval time.Duration
	// InventoryWorkers bounds concurrent Docker inspections.
	InventoryWorkers int
	// SecurityProcessInterval paces bounded Docker process snapshots.
	SecurityProcessInterval time.Duration
	// SecurityWorkers bounds concurrent container process snapshots.
	SecurityWorkers int
	// SecurityDiffInterval paces bounded writable-layer snapshots.
	SecurityDiffInterval time.Duration
	// Retention bounds per-area max age.
	RetentionMetrics       time.Duration
	RetentionNotifications time.Duration
	RetentionDeploys       time.Duration
	// AdminPassword seeds the bootstrap admin while no enabled admin
	// exists. Optional: when empty the first boot generates a one-time
	// password beside the database instead.
	AdminPassword string
	// CookieSecure sets the Secure cookie flag (behind TLS).
	CookieSecure bool
	// EnvKeyFile is the AES-256 key file (mode 0600) that encrypts env
	// values at rest; empty with EnvKey empty disables the env pillar.
	EnvKeyFile string
	// EnvKey is the hex-encoded dev alternative to EnvKeyFile.
	EnvKey string
	// WatchInterval paces nginx target polling.
	WatchInterval time.Duration
	// CutoverTimeout bounds one cutover run.
	CutoverTimeout time.Duration
	// RetentionErrors bounds occurrence max age.
	RetentionErrors time.Duration
	// MaxOccurrences caps stored occurrences per service at write time.
	MaxOccurrences int
	// RetentionLogs bounds log line max age.
	RetentionLogs time.Duration
	// RetentionSDKLogs bounds SDK log row max age.
	RetentionSDKLogs time.Duration
	// MaxLogLines caps stored log lines per service, newest kept.
	MaxLogLines int
	// LogPollInterval paces container log polling.
	LogPollInterval time.Duration
	// PostgresContainer is the postgres container name; empty disables postgres.
	PostgresContainer string
	PostgresAddress   string
	RedisAddress      string
	RedisTLS          bool
	// PostgresUser is the local-trust postgres role for health and jobs.
	PostgresUser string
	// PostgresDB is the database health checks and backups target.
	PostgresDB string
	// BackupDir holds pg_dump artifacts plus sha256 sidecars.
	BackupDir string
	// BackupKeep bounds newest backups retained after each backup.
	BackupKeep int
	// BackupInterval paces scheduled backups; zero disables them.
	BackupInterval time.Duration
	// RedisContainer is the redis container name; empty hides redis.
	RedisContainer string
	// ScriptsDir holds the deploy helper scripts; relative paths resolve
	// against the app working directory.
	ScriptsDir string
	// MaintenanceInterval paces bounded SQLite retention and checkpoint work.
	MaintenanceInterval time.Duration
	// SQLiteMaxBytes is the total SQLite storage budget.
	SQLiteMaxBytes int64
	// SQLiteBackupDir contains online SQLite snapshots.
	SQLiteBackupDir string
	// SQLiteBackupKeep controls raw expiry or the review threshold when compressing.
	SQLiteBackupKeep int
	// SQLiteBackupCompress archives older snapshots instead of expiring raw copies.
	SQLiteBackupCompress bool
	// DeployGuard enables pre-deployment capacity checks.
	DeployGuard bool
	// BuildCacheBudgetBytes sets the host build cache review threshold.
	BuildCacheBudgetBytes int64
	// RetentionPerformance bounds minute and hourly aggregate history.
	RetentionPerformance       time.Duration
	RetentionPerformanceHourly time.Duration
	// NginxTimingLog is an absolute path to the dedicated privacy-safe JSONL
	// source. Empty disables only the primary Nginx collector.
	NginxTimingLog     string
	PerformanceSources []PerformanceSource
	// RouteLabels is an operator-reviewed CSV of additional fixed labels, never raw paths.
	RouteLabels string
	// PerformanceServiceID attaches native source aggregates to one known
	// service. Runtime wiring verifies that the service exists.
	PerformanceServiceID string
	// PerformanceInterval paces native source sampling.
	PerformanceInterval time.Duration
	// SecurityEventLog is an absolute path to a dedicated privacy-safe JSONL
	// stream. Empty disables host security-event collection.
	SecurityEventLog              string
	SecurityEventServiceID        string
	SecurityEventInterval         time.Duration
	RetentionSecurityObservations time.Duration
	RetentionContainerEvents      time.Duration
	RetentionSecurityFindings     time.Duration
}

// Load reads configuration from the environment.
func Load() (Config, error) {
	return load(os.Getenv)
}

// listenConfig groups validated startup locations.
type listenConfig struct {
	addr       string
	db         string
	env        string
	hostRoot   string
	scriptsDir string
}

// scheduleConfig groups validated durations.
type scheduleConfig struct {
	metrics                time.Duration
	inventory              time.Duration
	inventoryWorkers       int
	securityProcess        time.Duration
	securityWorkers        int
	securityDiff           time.Duration
	retentionMetrics       time.Duration
	retentionNotifications time.Duration
	retentionDeploys       time.Duration
	retentionErrors        time.Duration
	watch                  time.Duration
	cutoverTimeout         time.Duration
	retentionLogs          time.Duration
	retentionSDKLogs       time.Duration
	logPoll                time.Duration
}

// ingestConfig groups validated ingestion caps.
type ingestConfig struct {
	maxOccurrences int
	maxLogLines    int
}

// adminConfig groups validated admin authentication settings.
type adminConfig struct {
	password   string
	secure     bool
	envKeyFile string
	envKey     string
}

// databaseConfig groups validated database health and backup settings.
type databaseConfig struct {
	container      string
	user           string
	dbName         string
	backupDir      string
	backupKeep     int
	backupInterval time.Duration
	redisContainer string
}

// storageConfig groups SQLite maintenance and performance retention settings.
type storageConfig struct {
	maintenanceInterval           time.Duration
	maxBytes                      int64
	backupDir                     string
	backupKeep                    int
	backupCompress                bool
	deployGuard                   bool
	buildCacheBudgetBytes         int64
	retentionPerformance          time.Duration
	retentionPerformanceHourly    time.Duration
	retentionSecurityObservations time.Duration
	retentionContainerEvents      time.Duration
	retentionSecurityFindings     time.Duration
}

type performanceConfig struct {
	additional                    []PerformanceSource
	routeLabels                   string
	postgresAddress, redisAddress string
	redisTLS                      bool
	nginxTimingLog                string
	serviceID                     string
	interval                      time.Duration
}

type securityEventConfig struct {
	path      string
	serviceID string
	interval  time.Duration
}

// load resolves configuration using getenv so tests can stub the environment.
func load(getenv func(string) string) (Config, error) {
	diagnostics, err := loadDiagnostics(getenv)
	if err != nil {
		return Config{}, err
	}
	mode := getenv("TOUCHGRASS_DOCKER_POLLING")
	if mode != "" && mode != "on" && mode != "off" {
		return Config{}, errors.New("TOUCHGRASS_DOCKER_POLLING must be on or off")
	}

	listen, err := loadListen(getenv)
	if err != nil {
		return Config{}, err
	}

	schedule, err := loadSchedule(getenv)
	if err != nil {
		return Config{}, err
	}

	admin, err := loadAdmin(getenv)
	if err != nil {
		return Config{}, err
	}

	ingest, err := loadIngest(getenv)
	if err != nil {
		return Config{}, err
	}

	database, err := loadDatabase(getenv)
	if err != nil {
		return Config{}, err
	}

	storage, err := loadStorage(getenv)
	if err != nil {
		return Config{}, err
	}

	performance, err := loadPerformance(getenv, database)
	if err != nil {
		return Config{}, err
	}
	securityEvents, err := loadSecurityEvents(getenv)
	if err != nil {
		return Config{}, err
	}

	return Config{
		Addr:                       listen.addr,
		DB:                         listen.db,
		Env:                        listen.env,
		HostRoot:                   listen.hostRoot,
		Diagnostics:                diagnostics,
		DisableDockerPolling:       mode == "off",
		MetricsInterval:            schedule.metrics,
		InventoryInterval:          schedule.inventory,
		InventoryWorkers:           schedule.inventoryWorkers,
		SecurityProcessInterval:    schedule.securityProcess,
		SecurityWorkers:            schedule.securityWorkers,
		SecurityDiffInterval:       schedule.securityDiff,
		RetentionMetrics:           schedule.retentionMetrics,
		RetentionNotifications:     schedule.retentionNotifications,
		RetentionDeploys:           schedule.retentionDeploys,
		AdminPassword:              admin.password,
		CookieSecure:               admin.secure,
		EnvKeyFile:                 admin.envKeyFile,
		EnvKey:                     admin.envKey,
		WatchInterval:              schedule.watch,
		CutoverTimeout:             schedule.cutoverTimeout,
		RetentionErrors:            schedule.retentionErrors,
		MaxOccurrences:             ingest.maxOccurrences,
		RetentionLogs:              schedule.retentionLogs,
		RetentionSDKLogs:           schedule.retentionSDKLogs,
		MaxLogLines:                ingest.maxLogLines,
		LogPollInterval:            schedule.logPoll,
		PostgresContainer:          database.container,
		PostgresUser:               database.user,
		PostgresDB:                 database.dbName,
		BackupDir:                  database.backupDir,
		BackupKeep:                 database.backupKeep,
		BackupInterval:             database.backupInterval,
		RedisContainer:             database.redisContainer,
		ScriptsDir:                 listen.scriptsDir,
		MaintenanceInterval:        storage.maintenanceInterval,
		SQLiteMaxBytes:             storage.maxBytes,
		SQLiteBackupDir:            storage.backupDir,
		SQLiteBackupKeep:           storage.backupKeep,
		SQLiteBackupCompress:       storage.backupCompress,
		DeployGuard:                storage.deployGuard,
		BuildCacheBudgetBytes:      storage.buildCacheBudgetBytes,
		RetentionPerformance:       storage.retentionPerformance,
		RetentionPerformanceHourly: storage.retentionPerformanceHourly,
		NginxTimingLog:             performance.nginxTimingLog,
		PerformanceSources:         performance.additional,
		RouteLabels:                performance.routeLabels,
		PerformanceServiceID:       performance.serviceID,
		PostgresAddress:            performance.postgresAddress, RedisAddress: performance.redisAddress, RedisTLS: performance.redisTLS,
		PerformanceInterval:           performance.interval,
		SecurityEventLog:              securityEvents.path,
		SecurityEventServiceID:        securityEvents.serviceID,
		SecurityEventInterval:         securityEvents.interval,
		RetentionSecurityObservations: storage.retentionSecurityObservations,
		RetentionContainerEvents:      storage.retentionContainerEvents,
		RetentionSecurityFindings:     storage.retentionSecurityFindings,
	}, nil
}

func loadSecurityEvents(getenv func(string) string) (securityEventConfig, error) {
	interval, err := parseDuration(getenv, securityEventIntervalEnvVar, defaultSecurityEventInterval)
	if err != nil {
		return securityEventConfig{}, err
	}
	path := strings.TrimSpace(getenv(securityEventLogEnvVar))
	serviceID := strings.TrimSpace(getenv(securityEventServiceIDEnvVar))
	if path != "" && !filepath.IsAbs(path) {
		return securityEventConfig{}, fmt.Errorf("invalid %s %q: want absolute path", securityEventLogEnvVar, path)
	}
	if (path == "") != (serviceID == "") {
		return securityEventConfig{}, fmt.Errorf("%s and %s must be configured together", securityEventLogEnvVar, securityEventServiceIDEnvVar)
	}
	return securityEventConfig{path: path, serviceID: serviceID, interval: interval}, nil
}

func validateRouteLabels(labels string) error {
	if labels == "" {
		return nil
	}

	if strings.Count(labels, ",") >= 128 {
		return fmt.Errorf("%s allows at most 128 labels", routeLabelsEnvVar)
	}

	valid := regexp.MustCompile("^[a-z][a-z0-9_]{0,39}$")
	for label := range strings.SplitSeq(labels, ",") {
		if !valid.MatchString(label) {
			return fmt.Errorf("invalid fixed label in %s", routeLabelsEnvVar)
		}
	}

	return nil
}

func loadPerformance(getenv func(string) string, database databaseConfig) (performanceConfig, error) {
	interval, err := parseDuration(getenv, performanceIntervalEnvVar, defaultPerformanceInterval)
	if err != nil {
		return performanceConfig{}, err
	}

	labels := getenv(routeLabelsEnvVar)
	if err := validateRouteLabels(labels); err != nil {
		return performanceConfig{}, err
	}

	path := getenv(nginxTimingLogEnvVar)
	if path != "" && !filepath.IsAbs(path) {
		return performanceConfig{}, fmt.Errorf("invalid %s %q: want absolute path", nginxTimingLogEnvVar, path)
	}
	serviceID := strings.TrimSpace(getenv(performanceServiceIDEnvVar))

	pg, redis := getenv("TOUCHGRASS_POSTGRES_ADDRESS"), getenv("TOUCHGRASS_REDIS_ADDRESS")
	if err := validateSource(pg, database.container); err != nil {
		return performanceConfig{}, fmt.Errorf("postgres: %w", err)
	}

	if err := validateSource(redis, database.redisContainer); err != nil {
		return performanceConfig{}, fmt.Errorf("redis: %w", err)
	}

	tls := getenv("TOUCHGRASS_REDIS_TLS")
	if tls != "" && (redis == "" || (tls != "on" && tls != "off")) {
		return performanceConfig{}, errors.New("TOUCHGRASS_REDIS_TLS requires an address and on or off")
	}

	if (pg != "" || redis != "" || path != "" || database.container != "" || database.redisContainer != "") && serviceID == "" {
		return performanceConfig{}, fmt.Errorf("%s is required when a performance source is enabled", performanceServiceIDEnvVar)
	}

	cfg := performanceConfig{
		postgresAddress: pg, redisAddress: redis, redisTLS: tls == "on",
		nginxTimingLog: path, serviceID: serviceID, interval: interval, routeLabels: labels,
	}
	cfg.additional, err = loadPerformanceSources(getenv, cfg, database)

	return cfg, err
}

// loadStorage validates bounded SQLite maintenance settings.
func loadStorage(getenv func(string) string) (storageConfig, error) {
	interval, err := parseDuration(getenv, maintenanceIntervalEnvVar, defaultMaintenanceInterval)
	if err != nil {
		return storageConfig{}, err
	}

	maxBytes, err := parsePositiveInt64(getenv, sqliteMaxBytesEnvVar, defaultSQLiteMaxBytes)
	if err != nil {
		return storageConfig{}, err
	}

	retentionPerformance, err := parseDuration(getenv, retentionPerformanceEnvVar, defaultRetentionPerformance)
	if err != nil {
		return storageConfig{}, err
	}

	retentionHourly, err := parseDuration(getenv, retentionPerformanceHourlyEnvVar, defaultRetentionPerfHourly)
	if err != nil {
		return storageConfig{}, err
	}
	retentionSecurityObservations, err := parseDuration(getenv, retentionSecurityObservationsEnvVar, defaultRetentionSecurityObservations)
	if err != nil {
		return storageConfig{}, err
	}
	retentionContainerEvents, err := parseDuration(getenv, retentionContainerEventsEnvVar, defaultRetentionContainerEvents)
	if err != nil {
		return storageConfig{}, err
	}
	retentionSecurityFindings, err := parseDuration(getenv, retentionSecurityFindingsEnvVar, defaultRetentionSecurityFindings)
	if err != nil {
		return storageConfig{}, err
	}

	backupDir := getenv(sqliteBackupDirEnvVar)
	if backupDir == "" {
		backupDir = defaultSQLiteBackupDir
	}

	backupKeep, err := parsePositiveInt(getenv, sqliteBackupKeepEnvVar, defaultSQLiteBackupKeep)
	if err != nil {
		return storageConfig{}, err
	}

	compress, err := optIn(getenv, sqliteBackupCompressEnvVar)
	if err != nil {
		return storageConfig{}, err
	}

	guard, err := optIn(getenv, deployGuardEnvVar)
	if err != nil {
		return storageConfig{}, err
	}

	budget, err := parsePositiveInt64(getenv, buildCacheBudgetEnvVar, defaultBuildCacheBudgetBytes)
	if err != nil {
		return storageConfig{}, err
	}

	return storageConfig{
		backupCompress: compress, deployGuard: guard, buildCacheBudgetBytes: budget,
		maintenanceInterval: interval, maxBytes: maxBytes, backupDir: backupDir, backupKeep: backupKeep,
		retentionPerformance: retentionPerformance, retentionPerformanceHourly: retentionHourly,
		retentionSecurityObservations: retentionSecurityObservations,
		retentionContainerEvents:      retentionContainerEvents,
		retentionSecurityFindings:     retentionSecurityFindings,
	}, nil
}

func optIn(getenv func(string) string, key string) (bool, error) {
	raw := getenv(key)
	if raw == "" {
		return false, nil
	}

	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s: want boolean", key)
	}

	return enabled, nil
}

// loadListen validates the listen address, database path, and environment.
func loadListen(getenv func(string) string) (listenConfig, error) {
	addr := getenv(addrEnvVar)
	if addr == "" {
		addr = defaultAddr
	}

	if _, _, err := net.SplitHostPort(addr); err != nil {
		return listenConfig{}, fmt.Errorf("invalid %s %q: %w", addrEnvVar, addr, err)
	}

	db := getenv(dbEnvVar)
	if db == "" {
		db = defaultDB
	}

	env := getenv(envEnvVar)
	if env == "" {
		env = defaultEnv
	}

	if env != envDev && env != envProd {
		return listenConfig{}, fmt.Errorf("invalid %s %q: want dev or prod", envEnvVar, env)
	}

	scriptsDir := getenv(scriptsDirEnvVar)
	if scriptsDir == "" {
		scriptsDir = defaultScriptsDir
	}
	hostRoot := getenv(hostRootEnvVar)
	if hostRoot == "" {
		hostRoot = defaultHostRoot
	}
	if !filepath.IsAbs(hostRoot) {
		return listenConfig{}, fmt.Errorf("invalid %s %q: want absolute path", hostRootEnvVar, hostRoot)
	}

	return listenConfig{addr: addr, db: db, env: env, hostRoot: hostRoot, scriptsDir: scriptsDir}, nil
}

// loadSchedule validates sampling, retention, watch, and cutover durations.
func loadSchedule(getenv func(string) string) (scheduleConfig, error) {
	metrics, err := parseDuration(getenv, metricsIntervalEnvVar, defaultMetricsInterval)
	if err != nil {
		return scheduleConfig{}, err
	}

	inventory, err := parseDuration(getenv, inventoryIntervalEnvVar, defaultInventoryInterval)
	if err != nil {
		return scheduleConfig{}, err
	}

	inventoryWorkers, err := parsePositiveInt(getenv, inventoryWorkersEnvVar, defaultInventoryWorkers)
	if err != nil {
		return scheduleConfig{}, err
	}
	if inventoryWorkers > 32 {
		raw := getenv(inventoryWorkersEnvVar)
		if raw == "" {
			raw = defaultInventoryWorkers
		}
		return scheduleConfig{}, fmt.Errorf("invalid %s %q: want integer from 1 to 32", inventoryWorkersEnvVar, raw)
	}

	securityProcess, err := parseDuration(getenv, securityProcessIntervalEnvVar, defaultSecurityProcessInterval)
	if err != nil {
		return scheduleConfig{}, err
	}
	securityWorkers, err := parsePositiveInt(getenv, securityWorkersEnvVar, defaultSecurityWorkers)
	if err != nil {
		return scheduleConfig{}, err
	}
	if securityWorkers > 32 {
		raw := getenv(securityWorkersEnvVar)
		if raw == "" {
			raw = defaultSecurityWorkers
		}
		return scheduleConfig{}, fmt.Errorf("invalid %s %q: want integer from 1 to 32", securityWorkersEnvVar, raw)
	}

	securityDiff, err := parseOptionalDuration(getenv, securityDiffIntervalEnvVar, defaultSecurityDiffInterval)
	if err != nil {
		return scheduleConfig{}, err
	}

	if securityDiff != 0 && (securityDiff < time.Minute || securityDiff > 24*time.Hour) {
		raw := getenv(securityDiffIntervalEnvVar)
		if raw == "" {
			raw = defaultSecurityDiffInterval
		}
		return scheduleConfig{}, fmt.Errorf("invalid %s %q: want duration from 1m to 24h", securityDiffIntervalEnvVar, raw)
	}

	retentionMetrics, err := parseDuration(getenv, retentionMetricsEnvVar, defaultRetentionMetrics)
	if err != nil {
		return scheduleConfig{}, err
	}

	retentionNotifications, err := parseDuration(getenv, retentionNotificationsEnvVar, defaultRetentionNotifications)
	if err != nil {
		return scheduleConfig{}, err
	}

	retentionDeploys, err := parseDuration(getenv, retentionDeploysEnvVar, defaultRetentionDeploys)
	if err != nil {
		return scheduleConfig{}, err
	}

	watch, err := parseDuration(getenv, watchIntervalEnvVar, defaultWatchInterval)
	if err != nil {
		return scheduleConfig{}, err
	}

	cutoverTimeout, err := parseDuration(getenv, cutoverTimeoutEnvVar, defaultCutoverTimeout)
	if err != nil {
		return scheduleConfig{}, err
	}

	retentionErrors, err := parseDuration(getenv, retentionErrorsEnvVar, defaultRetentionErrors)
	if err != nil {
		return scheduleConfig{}, err
	}

	retentionLogs, err := parseDuration(getenv, retentionLogsEnvVar, defaultRetentionLogs)
	if err != nil {
		return scheduleConfig{}, err
	}

	retentionSDKLogs, err := parseRetentionDays(getenv, retentionSDKLogsEnvVar, defaultRetentionSDKLogs)
	if err != nil {
		return scheduleConfig{}, err
	}

	logPoll, err := parseDuration(getenv, logPollIntervalEnvVar, defaultLogPollInterval)
	if err != nil {
		return scheduleConfig{}, err
	}

	return scheduleConfig{
		metrics:                metrics,
		inventory:              inventory,
		inventoryWorkers:       inventoryWorkers,
		securityProcess:        securityProcess,
		securityWorkers:        securityWorkers,
		securityDiff:           securityDiff,
		retentionMetrics:       retentionMetrics,
		retentionNotifications: retentionNotifications,
		retentionDeploys:       retentionDeploys,
		retentionErrors:        retentionErrors,
		watch:                  watch,
		cutoverTimeout:         cutoverTimeout,
		retentionLogs:          retentionLogs,
		retentionSDKLogs:       retentionSDKLogs,
		logPoll:                logPoll,
	}, nil
}

// loadIngest validates the per-service occurrence and log line caps.
func loadIngest(getenv func(string) string) (ingestConfig, error) {
	maxOccurrences, err := parsePositiveInt(getenv, maxOccurrencesEnvVar, defaultMaxOccurrences)
	if err != nil {
		return ingestConfig{}, err
	}

	maxLogLines, err := parsePositiveInt(getenv, maxLogLinesEnvVar, defaultMaxLogLines)
	if err != nil {
		return ingestConfig{}, err
	}

	return ingestConfig{maxOccurrences: maxOccurrences, maxLogLines: maxLogLines}, nil
}

// loadDatabase validates postgres health, backup, and redis settings.
// Empty container names are valid: they disable that probe.
func loadDatabase(getenv func(string) string) (databaseConfig, error) {
	user := getenv(postgresUserEnvVar)
	if user == "" {
		user = defaultPostgresUser
	}

	dbName := getenv(postgresDBEnvVar)
	if dbName == "" {
		dbName = defaultPostgresDB
	}

	backupDir := getenv(backupDirEnvVar)
	if backupDir == "" {
		backupDir = defaultBackupDir
	}

	backupKeep, err := parsePositiveInt(getenv, backupKeepEnvVar, defaultBackupKeep)
	if err != nil {
		return databaseConfig{}, err
	}

	backupInterval, err := parseBackupInterval(getenv)
	if err != nil {
		return databaseConfig{}, err
	}

	return databaseConfig{
		container:      getenv(postgresContainerEnvVar),
		user:           user,
		dbName:         dbName,
		backupDir:      backupDir,
		backupKeep:     backupKeep,
		backupInterval: backupInterval,
		redisContainer: getenv(redisContainerEnvVar),
	}, nil
}

// parseBackupInterval resolves the scheduled-backup cadence: empty means
// the default, zero ("0", "0s") disables scheduled backups, anything
// else must be a positive Go duration.
func parseBackupInterval(getenv func(string) string) (time.Duration, error) {
	raw := getenv(backupIntervalEnvVar)
	if raw == "" {
		raw = defaultBackupInterval
	}

	duration, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: want Go duration", backupIntervalEnvVar, raw)
	}

	if duration < 0 {
		return 0, fmt.Errorf("invalid %s %q: must not be negative", backupIntervalEnvVar, raw)
	}

	return duration, nil
}

// parsePositiveInt resolves a required positive integer setting.
func parsePositiveInt(getenv func(string) string, name, fallback string) (int, error) {
	raw := getenv(name)
	if raw == "" {
		raw = fallback
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, fmt.Errorf("invalid %s %q: want positive integer", name, raw)
	}

	return value, nil
}

// parsePositiveInt64 resolves a required positive 64-bit integer setting.
func parsePositiveInt64(getenv func(string) string, name, fallback string) (int64, error) {
	raw := getenv(name)
	if raw == "" {
		raw = fallback
	}

	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 {
		return 0, fmt.Errorf("invalid %s %q: want positive integer", name, raw)
	}

	return value, nil
}

// loadAdmin reads the optional admin password and validates the
// cookie-security flag. An empty password is valid: the first boot
// then generates a one-time password for the admin.
func loadAdmin(getenv func(string) string) (adminConfig, error) {
	password := getenv(adminPasswordEnvVar)

	secure := false

	if raw := getenv(cookieSecureEnvVar); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return adminConfig{}, fmt.Errorf("invalid %s %q: want boolean", cookieSecureEnvVar, raw)
		}

		secure = parsed
	}

	return adminConfig{
		password: password, secure: secure,
		envKeyFile: getenv(envKeyFileEnvVar), envKey: getenv(envKeyEnvVar),
	}, nil
}

// parseRetentionDays reads a day-count retention variable with a
// default, accepting a plain day count ("7") or — for consistency
// with the other retention variables — a Go duration ("168h").
func parseRetentionDays(getenv func(string) string, name, def string) (time.Duration, error) {
	raw := getenv(name)
	if raw == "" {
		raw = def
	}

	if days, err := strconv.Atoi(raw); err == nil {
		if days < 1 {
			return 0, fmt.Errorf("invalid %s %q: must be positive", name, raw)
		}

		return time.Duration(days) * 24 * time.Hour, nil
	}

	duration, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: want day count or Go duration", name, raw)
	}

	if duration <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be positive", name, raw)
	}

	return duration, nil
}

// parseOptionalDuration reads a Go duration where zero explicitly disables
// the scheduled operation and negative values remain invalid.
func parseOptionalDuration(getenv func(string) string, name, def string) (time.Duration, error) {
	raw := getenv(name)
	if raw == "" {
		raw = def
	}

	duration, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: want Go duration", name, raw)
	}

	if duration < 0 {
		return 0, fmt.Errorf("invalid %s %q: must not be negative", name, raw)
	}

	return duration, nil
}

// parseDuration reads a Go duration variable with a default.
func parseDuration(getenv func(string) string, name, def string) (time.Duration, error) {
	raw := getenv(name)
	if raw == "" {
		raw = def
	}

	duration, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: want Go duration", name, raw)
	}

	if duration <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be positive", name, raw)
	}

	return duration, nil
}

func validateSource(address, container string) error {
	if address == "" {
		return nil
	}

	if container != "" {
		return errors.New("choose either a container or an address")
	}

	host, port, err := net.SplitHostPort(address)

	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || number == 0 || host == "" || strings.ContainsAny(host, "/@?#=, \t\r\n") || strings.HasPrefix(host, "-") {
		return errors.New("expected host:port without credentials")
	}

	return nil
}
