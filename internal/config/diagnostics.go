package config

import (
	"errors"

	"github.com/oralecarlangelo/touchgrass/internal/nginxlog"
)

// Diagnostics controls local collection and the separate profiling helper.
type Diagnostics struct {
	Enabled        bool
	Notify         bool
	Capture        bool
	ProtectedRoute string
}

func loadDiagnostics(getenv func(string) string) (Diagnostics, error) {
	const disabled = "off"

	var settings Diagnostics

	switch getenv("TOUCHGRASS_DIAGNOSTICS") {
	case "", disabled:
	case "observe":
		settings.Enabled = true
	case "alerts":
		settings.Enabled = true
		settings.Notify = true
	default:
		return settings, errors.New("TOUCHGRASS_DIAGNOSTICS must be off, observe or alerts")
	}

	switch getenv("TOUCHGRASS_PROFILER") {
	case "", disabled:
	case "on":
		if !settings.Enabled {
			return settings, errors.New("TOUCHGRASS_PROFILER requires diagnostics")
		}

		settings.Capture = true
	default:
		return settings, errors.New("TOUCHGRASS_PROFILER must be on or off")
	}

	settings.ProtectedRoute = getenv("TOUCHGRASS_PROTECTED_ROUTE")
	if settings.ProtectedRoute != "" && (!nginxlog.KnownRoute(settings.ProtectedRoute) || getenv("TOUCHGRASS_NGINX_TIMING_LOG") == "") {
		return settings, errors.New("TOUCHGRASS_PROTECTED_ROUTE requires a canonical family and Nginx timing log")
	}

	if settings.Enabled && getenv("TOUCHGRASS_DOCKER_POLLING") == disabled {
		return settings, errors.New("diagnostics require local inventory")
	}

	return settings, nil
}
