package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/config"
	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/service"
	"github.com/oralecarlangelo/touchgrass/internal/store"
)

// envDetectTimeout bounds the docker listing used for compose labels.
const envDetectTimeout = 10 * time.Second

// runEnvDetect proposes an env block for a service and, with --save,
// merges it into the service config through the audited update path.
func runEnvDetect(args []string) error {
	fs := flag.NewFlagSet("env detect", flag.ContinueOnError)
	serviceID := fs.String("service", "", "managed service id (required)")
	path := fs.String("path", "", "check this env file instead of scanning compose files")
	save := fs.Bool("save", false, "save the suggested env block into the service config")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}

		return fmt.Errorf("parsing env detect flags: %w", err)
	}

	if *serviceID == "" {
		return errors.New("--service is required")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := store.Open(cfg.DB)
	if err != nil {
		return err
	}

	defer func() {
		if err := db.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "touchgrass: closing database: %v\n", err)
		}
	}()

	services := store.NewServiceStore(db)
	onboarding := service.NewOnboarding(service.OnboardingConfig{
		Services:   services,
		Docker:     detectLister(),
		Audit:      service.NewAudit(services, store.NewAuditStore(db)),
		ScriptsDir: cfg.ScriptsDir,
	})

	ctx, cancel := context.WithTimeout(context.Background(), envDetectTimeout)
	defer cancel()

	detection, err := onboarding.DetectEnv(ctx, *serviceID, *path)
	if err != nil {
		return err
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(detection); err != nil {
		return fmt.Errorf("writing detection: %w", err)
	}

	if !*save {
		return nil
	}

	if detection.Suggested == nil {
		return errors.New("nothing to save: no env file was detected")
	}

	if err := onboarding.SaveEnvConfig(ctx, *serviceID, *detection.Suggested, cliActor()); err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "saved the env block; run the setup lines above first if any are listed")

	return nil
}

// detectLister returns a docker lister for compose labels, or nil when
// docker is unavailable; detection then scans compose_dir only.
func detectLister() docker.Lister {
	client, err := docker.New()
	if err != nil {
		return nil
	}

	return client
}
