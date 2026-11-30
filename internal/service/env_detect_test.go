package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// testDetectServiceID is the generic service the detection tests create.
const testDetectServiceID = "shop-web"

func TestScanEnvFiles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
		want []string
	}{
		{name: "scalar in anchor", yaml: "x-app: &app\n  env_file: ${ENV_FILE:-/etc/app/env} # host file\n", want: []string{"${ENV_FILE:-/etc/app/env}"}},
		{name: "quoted scalar", yaml: "services:\n  web:\n    env_file: \"./web.env\"\n", want: []string{"./web.env"}},
		{name: "block list", yaml: "services:\n  web:\n    env_file:\n      - a.env\n      - 'b.env'\n    image: x\n", want: []string{"a.env", "b.env"}},
		{name: "long form", yaml: "services:\n  web:\n    env_file:\n      - path: ./c.env\n        required: false\n", want: []string{"./c.env"}},
		{name: "flow list", yaml: "services:\n  web:\n    env_file: [a.env, \"b.env\"]\n", want: []string{"a.env", "b.env"}},
		{name: "none", yaml: "services:\n  web:\n    environment:\n      A: 1\n", want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := scanEnvFiles([]byte(tt.yaml)); !slices.Equal(got, tt.want) {
				t.Errorf("scanEnvFiles() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExpandComposeVars(t *testing.T) {
	t.Parallel()

	vars := map[string]string{"SET": "/srv/set.env", "EMPTY": ""}

	tests := []struct {
		raw  string
		want string
	}{
		{raw: "${SET:-/x}", want: "/srv/set.env"},
		{raw: "${EMPTY:-/fallback}", want: "/fallback"},
		{raw: "${UNSET-/dash}", want: "/dash"},
		{raw: "${UNSET}", want: "${UNSET}"},
		{raw: "/plain", want: "/plain"},
	}

	for _, tt := range tests {
		if got := expandComposeVars(tt.raw, vars); got != tt.want {
			t.Errorf("expandComposeVars(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

// detectFixture creates a service whose compose dir holds files.
func detectFixture(t *testing.T, files map[string]string, lister docker.Lister) (*Onboarding, string, string) {
	t.Helper()

	db := openInventoryDB(t)
	services := store.NewServiceStore(db)
	dir := t.TempDir()

	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(content, "@DIR@", dir)), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
	}

	if err := services.Create(context.Background(), model.Service{
		ID: testDetectServiceID, Name: testDetectServiceID, Strategy: model.StrategyRecreate, ComposeProject: testOnboardProject, ComposeDir: dir,
	}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	onboarding := NewOnboarding(OnboardingConfig{
		Services: services, Docker: lister, Audit: NewAudit(services, store.NewAuditStore(db)), ScriptsDir: t.TempDir(),
	})

	return onboarding, testDetectServiceID, dir
}

func TestDetectEnvReadableComposeTarget(t *testing.T) {
	t.Parallel()

	onboarding, id, dir := detectFixture(t, map[string]string{
		"compose.yaml": "services:\n  web:\n    env_file: ${APP_ENV:-./missing.env}\n",
		".env":         "APP_ENV=@DIR@/app.env\n",
		"app.env":      "A=1\n",
	}, stubLister{})

	got, err := onboarding.DetectEnv(context.Background(), id, "")
	if err != nil {
		t.Fatalf("DetectEnv() error = %v", err)
	}

	want := filepath.Join(dir, "app.env")
	if len(got.Candidates) != 1 || got.Candidates[0].Path != want || !got.Candidates[0].Readable {
		t.Fatalf("candidates = %+v, want one readable %s", got.Candidates, want)
	}

	if got.Suggested == nil || got.Suggested.Target.Path != want || got.Suggested.ReadCmd != "" || got.Suggested.Target.Mode != "0600" {
		t.Errorf("suggested = %+v, want a direct target with mode 0600", got.Suggested)
	}

	if len(got.Setup) != 0 {
		t.Errorf("setup = %q, want none for a readable target", got.Setup)
	}
}

func TestDetectEnvUsesContainerConfigFilesLabel(t *testing.T) {
	t.Parallel()

	elsewhere := t.TempDir()

	compose := filepath.Join(elsewhere, "stack.yml")
	if err := os.WriteFile(compose, []byte("x: &a\n  env_file: ./stack.env\n"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	lister := stubLister{containers: []docker.Container{{Name: "shop-web-1", Labels: map[string]string{
		docker.LabelComposeProject: testOnboardProject, labelComposeConfigFiles: compose,
	}}}}
	onboarding, id, _ := detectFixture(t, map[string]string{}, lister)

	got, err := onboarding.DetectEnv(context.Background(), id, "")
	if err != nil {
		t.Fatalf("DetectEnv() error = %v", err)
	}

	if len(got.Candidates) != 1 || got.Candidates[0].Path != filepath.Join(elsewhere, "stack.env") || got.Candidates[0].Exists {
		t.Errorf("candidates = %+v, want the label's relative env_file, not yet existing", got.Candidates)
	}
}

func TestDetectEnvUnreadableTargetSuggestsAdapter(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root can read any file")
	}

	onboarding, id, dir := detectFixture(t, map[string]string{"secret.env": "A=1\n"}, stubLister{})
	path := filepath.Join(dir, "secret.env")

	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("Chmod() error = %v", err)
	}

	got, err := onboarding.DetectEnv(context.Background(), id, path)
	if err != nil {
		t.Fatalf("DetectEnv() error = %v", err)
	}

	adapter := filepath.Join(onboarding.scriptsDir, envFileAdapterScript)
	if got.Suggested == nil || got.Suggested.ReadCmd != "sudo -n "+adapter+" read "+path ||
		got.Suggested.WriteCmd != "sudo -n "+adapter+" write "+path || got.Suggested.Sudo {
		t.Fatalf("suggested = %+v, want adapter read/write commands", got.Suggested)
	}

	setup := strings.Join(got.Setup, "\n")
	for _, want := range []string{"install -o root -g root -m 0755", adapter + " read " + path, "visudo -cf"} {
		if !strings.Contains(setup, want) {
			t.Errorf("setup = %q, want it to contain %q", setup, want)
		}
	}

	if _, err := onboarding.DetectEnv(context.Background(), id, "relative.env"); err == nil {
		t.Error("DetectEnv(relative path) error = nil, want invalid input")
	}
}

func TestDetectEnvNothingFound(t *testing.T) {
	t.Parallel()

	onboarding, id, _ := detectFixture(t, map[string]string{"compose.yaml": "services:\n  web:\n    image: x\n"}, stubLister{})

	got, err := onboarding.DetectEnv(context.Background(), id, "")
	if err != nil {
		t.Fatalf("DetectEnv() error = %v", err)
	}

	if got.Suggested != nil || len(got.Warnings) == 0 {
		t.Errorf("detection = %+v, want no suggestion and a warning", got)
	}
}

func TestDetectEnvUnreadableComposeDoesNotGuess(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root can read any file")
	}

	onboarding, id, dir := detectFixture(t, map[string]string{
		"compose.yaml": "services:\n  web:\n    env_file: /etc/real/env\n",
		".env":         "ENV_FILE=/etc/real/env\n",
	}, stubLister{})

	if err := os.Chmod(filepath.Join(dir, "compose.yaml"), 0o000); err != nil {
		t.Fatalf("Chmod() error = %v", err)
	}

	got, err := onboarding.DetectEnv(context.Background(), id, "")
	if err != nil {
		t.Fatalf("DetectEnv() error = %v", err)
	}

	if len(got.Candidates) != 0 || got.Suggested != nil {
		t.Errorf("detection = %+v, want no candidate rather than the project .env", got)
	}

	if !strings.Contains(strings.Join(got.Warnings, "\n"), "pass its path") {
		t.Errorf("warnings = %q, want a pass-its-path hint", got.Warnings)
	}
}
