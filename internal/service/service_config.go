package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	// maxServiceConfigBytes bounds a stored service config document.
	maxServiceConfigBytes = 64 << 10
	// maxEnvCommandLength bounds each env adapter command.
	maxEnvCommandLength = 1024
	// maxEnvProbeTimeoutSecs bounds the env apply probe window.
	maxEnvProbeTimeoutSecs = 600
)

// envOwnerPattern accepts user or user:group with POSIX-portable names.
var envOwnerPattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]*(:[a-z_][a-z0-9_-]*)?$`)

// envModePattern accepts a three or four digit octal file mode.
var envModePattern = regexp.MustCompile(`^0?[0-7]{3}$`)

// ConfigView is a service's editable definition.
type ConfigView struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Strategy       model.Strategy  `json:"strategy"`
	ComposeProject string          `json:"compose_project"`
	ComposeDir     string          `json:"compose_dir"`
	Config         json.RawMessage `json:"config"`
}

// Config returns the stored definition of a service for editing.
func (o *Onboarding) Config(ctx context.Context, id string) (ConfigView, error) {
	def, err := o.services.Get(ctx, id)
	if err != nil {
		return ConfigView{}, fmt.Errorf("loading service: %w", err)
	}

	config := def.Config
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}

	return ConfigView{
		ID:             def.ID,
		Name:           def.Name,
		Strategy:       def.Strategy,
		ComposeProject: def.ComposeProject,
		ComposeDir:     def.ComposeDir,
		Config:         config,
	}, nil
}

// UpdateConfig replaces a service's strategy config after validating it
// like creation does (required fields, executable scripts) plus the
// optional "env" block. The audit entry names the changed top-level
// keys, never their values.
func (o *Onboarding) UpdateConfig(ctx context.Context, id string, raw json.RawMessage, actor string) error {
	if actor == "" {
		return fmt.Errorf("%w: actor is required", ErrInvalidInput)
	}

	def, err := o.services.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("loading service: %w", err)
	}

	next, err := decodeConfigObject(raw)
	if err != nil {
		return err
	}

	candidate := def
	candidate.Config = raw

	if err := o.validateConfig(candidate, def.Strategy); err != nil {
		return err
	}

	if err := validateEnvBlock(candidate); err != nil {
		return err
	}

	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return fmt.Errorf("%w: config is not valid JSON", ErrInvalidInput)
	}

	if err := o.services.UpdateConfig(ctx, id, compact.Bytes()); err != nil {
		return fmt.Errorf("updating service config: %w", err)
	}

	previous, err := decodeConfigObject(def.Config)
	if err != nil {
		previous = map[string]json.RawMessage{}
	}

	if _, err := o.audit.Record(ctx, model.AuditRecord{
		ServiceID: id,
		Actor:     actor,
		Action:    model.AuditServiceUpdate,
		Result:    model.AuditSuccess,
		Detail:    "updated config: " + describeConfigChange(previous, next),
	}); err != nil {
		return fmt.Errorf("auditing service config update: %w", err)
	}

	return nil
}

// decodeConfigObject requires raw to be one bounded JSON object.
func decodeConfigObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) > maxServiceConfigBytes {
		return nil, fmt.Errorf("%w: config exceeds %d bytes", ErrInvalidInput, maxServiceConfigBytes)
	}

	object := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, fmt.Errorf("%w: config must be a JSON object", ErrInvalidInput)
	}

	return object, nil
}

// describeConfigChange lists added, changed and removed top-level keys.
func describeConfigChange(previous, next map[string]json.RawMessage) string {
	changes := []string{}

	for key, value := range next {
		old, found := previous[key]

		switch {
		case !found:
			changes = append(changes, "+"+key)
		case !jsonEqual(old, value):
			changes = append(changes, "~"+key)
		}
	}

	for key := range previous {
		if _, found := next[key]; !found {
			changes = append(changes, "-"+key)
		}
	}

	if len(changes) == 0 {
		return "no changes"
	}

	slices.Sort(changes)

	return strings.Join(changes, " ")
}

// jsonEqual compares two JSON documents ignoring insignificant whitespace.
func jsonEqual(left, right json.RawMessage) bool {
	var a, b bytes.Buffer
	if json.Compact(&a, left) != nil || json.Compact(&b, right) != nil {
		return bytes.Equal(left, right)
	}

	return bytes.Equal(a.Bytes(), b.Bytes())
}

// validateEnvBlock checks the optional "env" block. A block without a
// target path leaves env unconfigured and is accepted as-is.
func validateEnvBlock(def model.Service) error {
	cfg, configured, err := model.EnvConfigOf(def)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}

	if !configured {
		return nil
	}

	if err := validateEnvTarget(cfg.Target); err != nil {
		return err
	}

	if err := validateEnvCommands(cfg); err != nil {
		return err
	}

	return validateEnvProbe(cfg)
}

// validateEnvTarget checks path, owner and mode of the managed file.
func validateEnvTarget(target model.EnvTarget) error {
	path := target.Path
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("%w: env.target.path %q must be an absolute, clean file path", ErrInvalidInput, path)
	}

	if target.Owner != "" && !envOwnerPattern.MatchString(target.Owner) {
		return fmt.Errorf("%w: env.target.owner %q (want user or user:group)", ErrInvalidInput, target.Owner)
	}

	if target.Mode != "" && !envModePattern.MatchString(target.Mode) {
		return fmt.Errorf("%w: env.target.mode %q (want octal such as 0600)", ErrInvalidInput, target.Mode)
	}

	return nil
}

// validateEnvCommands keeps every adapter command to one bounded line.
func validateEnvCommands(cfg model.EnvConfig) error {
	commands := []struct{ name, command string }{
		{name: "validate_cmd", command: cfg.ValidateCmd},
		{name: "restart_cmd", command: cfg.RestartCmd},
		{name: "read_cmd", command: cfg.ReadCmd},
		{name: "write_cmd", command: cfg.WriteCmd},
	}

	for _, entry := range commands {
		if len(entry.command) > maxEnvCommandLength || strings.ContainsAny(entry.command, "\r\n\x00") {
			return fmt.Errorf(
				"%w: env.%s must be one line of at most %d bytes",
				ErrInvalidInput,
				entry.name,
				maxEnvCommandLength,
			)
		}
	}

	return nil
}

// validateEnvProbe checks the optional probe URL and its timeout.
func validateEnvProbe(cfg model.EnvConfig) error {
	if cfg.ProbeURL != "" {
		parsed, err := url.Parse(cfg.ProbeURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("%w: env.probe_url %q must be an http(s) URL", ErrInvalidInput, cfg.ProbeURL)
		}
	}

	if cfg.ProbeTimeoutSecs < 0 || cfg.ProbeTimeoutSecs > maxEnvProbeTimeoutSecs {
		return fmt.Errorf(
			"%w: env.probe_timeout_secs must be between 0 and %d",
			ErrInvalidInput,
			maxEnvProbeTimeoutSecs,
		)
	}

	return nil
}

// SaveEnvConfig sets the "env" block of a service's config, keeping every
// other key, through the validated and audited UpdateConfig path.
func (o *Onboarding) SaveEnvConfig(ctx context.Context, id string, env model.EnvConfig, actor string) error {
	def, err := o.services.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("loading service: %w", err)
	}

	config := map[string]json.RawMessage{}
	if len(def.Config) > 0 {
		if err := json.Unmarshal(def.Config, &config); err != nil {
			return fmt.Errorf("%w: stored config is not a JSON object", ErrInvalidInput)
		}
	}

	block, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("encoding env block: %w", err)
	}

	config["env"] = block

	raw, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}

	return o.UpdateConfig(ctx, id, raw, actor)
}
