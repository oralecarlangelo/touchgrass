package config

import "testing"

func TestDiagnosticsModes(t *testing.T) {
	t.Parallel()

	env := map[string]string{}

	get := func(key string) string { return env[key] }
	if cfg, err := loadDiagnostics(get); err != nil || cfg.Enabled || cfg.Capture || cfg.Notify {
		t.Fatal(cfg, err)
	}

	env["TOUCHGRASS_PROFILER"] = "on"

	if _, err := loadDiagnostics(get); err == nil {
		t.Fatal("capture without local diagnostics")
	}

	env["TOUCHGRASS_DIAGNOSTICS"] = "observe"

	if cfg, err := loadDiagnostics(get); err != nil || !cfg.Enabled || !cfg.Capture || cfg.Notify {
		t.Fatal(cfg, err)
	}

	env["TOUCHGRASS_DIAGNOSTICS"] = "alerts"
	env["TOUCHGRASS_PROTECTED_ROUTE"] = "bogus"
	env[nginxTimingLogEnvVar] = "fixture.log"

	if _, err := loadDiagnostics(get); err == nil {
		t.Fatal("unknown guard")
	}

	env["TOUCHGRASS_PROTECTED_ROUTE"] = "auth"

	if cfg, err := loadDiagnostics(get); err != nil || !cfg.Notify {
		t.Fatal(cfg, err)
	}
}
