package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

const (
	testConfigPath    = "path"
	testConfigTarget  = "target"
	testConfigEnvFile = "/srv/.env"
	testConfigHealth  = "health_url"
	testConfigService = "service"
)

// configFixture creates one generic recreate service and returns the
// onboarding service, the audit reader and the script paths.
func configFixture(t *testing.T) (*Onboarding, *Audit, createScripts, string) {
	t.Helper()

	db := openInventoryDB(t)
	services := store.NewServiceStore(db)
	audit := NewAudit(services, store.NewAuditStore(db))
	onboarding := NewOnboarding(OnboardingConfig{
		Services: services, Docker: stubLister{}, Prober: stubProber{}, Audit: audit, ScriptsDir: t.TempDir(),
	})

	scripts := writeCreateScripts(t)
	input := validRecreateInput(t.TempDir())
	expandPlaceholders(&input, scripts)

	if _, err := onboarding.Create(context.Background(), input, testAdminActor); err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}

	return onboarding, audit, scripts, input.ID
}

// recreateConfigWithEnv renders a recreate config with an env block.
func recreateConfigWithEnv(scripts createScripts, env map[string]any) json.RawMessage {
	config := map[string]any{
		testConfigService: "web", testConfigHealth: "http://127.0.0.1:4201/health",
		"deploy_script": scripts.deploy, "rollback_script": scripts.rollback,
	}
	if env != nil {
		config["env"] = env
	}

	raw, err := json.Marshal(config)
	if err != nil {
		panic(err)
	}

	return raw
}

func TestOnboardingUpdateConfig(t *testing.T) {
	t.Parallel()

	validEnv := map[string]any{
		testConfigTarget: map[string]any{testConfigPath: "/srv/app/.env", "owner": "app:app", "mode": "0640"},
		"sudo":           true, "validate_cmd": "", "restart_cmd": "", "probe_url": "",
	}

	tests := []struct {
		name    string
		config  func(createScripts) json.RawMessage
		wantErr error
		wantMsg string
	}{
		{name: "adds env block", config: func(s createScripts) json.RawMessage { return recreateConfigWithEnv(s, validEnv) }},
		{
			name: "not an object", config: func(createScripts) json.RawMessage { return json.RawMessage(`[1]`) },
			wantErr: ErrInvalidInput, wantMsg: "JSON object",
		},
		{name: "missing strategy field", config: func(createScripts) json.RawMessage {
			return json.RawMessage(`{"service":"web"}`)
		}, wantErr: ErrInvalidInput, wantMsg: "health_url"},
		{name: "relative env path", config: func(s createScripts) json.RawMessage {
			return recreateConfigWithEnv(s, map[string]any{testConfigTarget: map[string]any{testConfigPath: "app/.env"}})
		}, wantErr: ErrInvalidInput, wantMsg: "absolute"},
		{name: "bad env mode", config: func(s createScripts) json.RawMessage {
			return recreateConfigWithEnv(s, map[string]any{testConfigTarget: map[string]any{testConfigPath: testConfigEnvFile, "mode": "777x"}})
		}, wantErr: ErrInvalidInput, wantMsg: "octal"},
		{name: "bad env owner", config: func(s createScripts) json.RawMessage {
			return recreateConfigWithEnv(s, map[string]any{testConfigTarget: map[string]any{testConfigPath: testConfigEnvFile, "owner": "a b"}})
		}, wantErr: ErrInvalidInput, wantMsg: "owner"},
		{name: "multi-line command", config: func(s createScripts) json.RawMessage {
			return recreateConfigWithEnv(s, map[string]any{
				testConfigTarget: map[string]any{testConfigPath: testConfigEnvFile}, "restart_cmd": "a\nb",
			})
		}, wantErr: ErrInvalidInput, wantMsg: "restart_cmd"},
		{name: "non-http probe", config: func(s createScripts) json.RawMessage {
			return recreateConfigWithEnv(s, map[string]any{
				testConfigTarget: map[string]any{testConfigPath: testConfigEnvFile}, "probe_url": "file:///etc/passwd",
			})
		}, wantErr: ErrInvalidInput, wantMsg: "probe_url"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			onboarding, audit, scripts, id := configFixture(t)
			ctx := context.Background()

			err := onboarding.UpdateConfig(ctx, id, tt.config(scripts), testAdminActor)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || !strings.Contains(err.Error(), tt.wantMsg) {
					t.Fatalf("UpdateConfig() error = %v, want %v containing %q", err, tt.wantErr, tt.wantMsg)
				}

				return
			}

			if err != nil {
				t.Fatalf("UpdateConfig() error = %v, want nil", err)
			}

			requireSavedEnv(t, onboarding, audit, id)
		})
	}
}

// requireSavedEnv checks the stored env block and its audit entry.
func requireSavedEnv(t *testing.T, onboarding *Onboarding, audit *Audit, id string) {
	t.Helper()

	ctx := context.Background()

	view, err := onboarding.Config(ctx, id)
	if err != nil {
		t.Fatalf("Config() error = %v, want nil", err)
	}

	cfg, configured, err := model.EnvConfigOf(model.Service{ID: id, Config: view.Config})
	if err != nil || !configured || cfg.Target.Path != "/srv/app/.env" || !cfg.Sudo {
		t.Fatalf("EnvConfigOf() = (%+v, %t, %v), want the saved env block", cfg, configured, err)
	}

	entries, err := audit.List(ctx, id, 10)
	if err != nil {
		t.Fatalf("audit List() error = %v", err)
	}

	if entries[0].Action != model.AuditServiceUpdate || entries[0].Detail != "updated config: +env" {
		t.Errorf("audit = (%q, %q), want (service_update, updated config: +env)", entries[0].Action, entries[0].Detail)
	}
}

func TestOnboardingUpdateConfigRejectsUnknownServiceAndActor(t *testing.T) {
	t.Parallel()

	onboarding, _, scripts, id := configFixture(t)
	ctx := context.Background()
	raw := recreateConfigWithEnv(scripts, nil)

	if err := onboarding.UpdateConfig(ctx, "missing", raw, testAdminActor); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("UpdateConfig(missing) error = %v, want ErrServiceNotFound", err)
	}

	if err := onboarding.UpdateConfig(ctx, id, raw, ""); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("UpdateConfig(no actor) error = %v, want ErrInvalidInput", err)
	}
}

func TestOnboardingDraftRecreateScripts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		installed  []string
		wantDeploy string
		wantNote   string
	}{
		{
			name: "recreate scripts installed", installed: []string{recreateDeployScript, recreateRollbackScript},
			wantDeploy: recreateDeployScript, wantNote: "",
		},
		{
			name: "observe-only fallback", installed: []string{observeOnlyScript},
			wantDeploy: observeOnlyScript, wantNote: "monitored only",
		},
		{name: "nothing installed", installed: nil, wantDeploy: recreateDeployScript, wantNote: "no deploy scripts"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for _, name := range tt.installed {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // test script must be executable.
					t.Fatalf("WriteFile() error = %v", err)
				}
			}

			onboarding := NewOnboarding(OnboardingConfig{Docker: stubLister{containers: []docker.Container{}}, ScriptsDir: dir})
			draft := model.ServiceSuggestion{}
			note := onboarding.draftRecreateScripts(&draft)

			if draft.DeployScript != filepath.Join(dir, tt.wantDeploy) {
				t.Errorf("deploy_script = %q, want %q", draft.DeployScript, filepath.Join(dir, tt.wantDeploy))
			}

			if (tt.wantNote == "") != (note == "") || !strings.Contains(note, tt.wantNote) {
				t.Errorf("note = %q, want containing %q", note, tt.wantNote)
			}
		})
	}
}

func TestOnboardingSaveEnvConfigKeepsStrategyKeys(t *testing.T) {
	t.Parallel()

	onboarding, audit, _, id := configFixture(t)
	ctx := context.Background()
	env := model.EnvConfig{
		Target:  model.EnvTarget{Path: "/srv/app/.env"},
		ReadCmd: "sudo -n /opt/touchgrass/scripts/env-file.sh read /srv/app/.env", Sudo: true,
	}

	if err := onboarding.SaveEnvConfig(ctx, id, env, testAdminActor); err != nil {
		t.Fatalf("SaveEnvConfig() error = %v", err)
	}

	view, err := onboarding.Config(ctx, id)
	if err != nil {
		t.Fatalf("Config() error = %v", err)
	}

	if !strings.Contains(string(view.Config), `"deploy_script"`) || !strings.Contains(string(view.Config), "env-file.sh read") {
		t.Errorf("config = %s, want strategy keys kept and the env block saved", view.Config)
	}

	requireSavedEnv(t, onboarding, audit, id)
}
