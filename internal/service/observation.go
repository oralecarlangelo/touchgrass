package service

import (
	"os"
	"strings"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

// The operator may opt a recreate service into observing both colors of the
// same compose service. Never change deployment, environment or cutover targets.
func observedNames(def model.Service, base string) []string {
	names := []string{base}
	if def.ID == "" || def.ComposeProject == "" || def.Strategy != model.StrategyRecreate {
		return names
	}

	i := strings.LastIndexByte(base, '-')
	if i <= 0 {
		return names
	}
	// Match the final token, including names that contain hyphens.
	prefix, color := base[:i], base[i+1:]
	if color != "blue" && color != "green" {
		return names
	}

	target := def.ID + "=" + def.ComposeProject + "/" + prefix
	for part := range strings.SplitSeq(os.Getenv("TOUCHGRASS_OBSERVE_PAIRS"), ",") {
		if strings.TrimSpace(part) == target {
			return []string{prefix + "-blue", prefix + "-green"}
		}
	}

	return names
}

func observedServices(def model.Service) ([]string, error) {
	names, err := serviceNames(def)
	if err != nil || len(names) != 1 {
		return names, err
	}

	return observedNames(def, names[0]), nil
}
