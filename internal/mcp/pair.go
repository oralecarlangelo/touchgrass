package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const metadataFile = "profile.json"

var (
	installationID = regexp.MustCompile("^[a-f0-9]{32}$")
	grantID        = regexp.MustCompile("^[A-Z2-7]{26}$")
	errPin         = errors.New("unpaired or invalid profile, verify installation and pair again")
)

type binding struct {
	Installation string
	Profile      string
	Identity     model.DeveloperIdentity
	Checksum     [32]byte
}

func (b binding) summary() string {
	g := b.Identity
	return fmt.Sprintf("installation=%s grant=%s label=%q environment=%q services=%q logs=%t diagnostics=%t metadata=%t proposals=%t expires=%s", b.Installation, g.ID, g.Label, g.Environment, g.Services, g.Logs, g.Diagnostics, g.Metadata, g.Propose, time.Unix(g.Expires, 0).UTC().Format(time.RFC3339))
}

func (p profile) report() {
	if p.name == "" {
		fmt.Fprintln(os.Stderr, "Touchgrass connected (legacy, no profile pin). Use --profile NAME for multiple systems.")
		return
	}

	fmt.Fprintln(os.Stderr, p.name, "verified", p.pin.summary())
}

func (p *profile) load() error {
	path := filepath.Join(p.dir, metadataFile)
	if !owned(path, 0, 0o600) {
		return errPin
	}

	f, err := os.Open(path) //nolint:gosec // Fixed metadata filename under an owner-only directory.
	if err != nil {
		return errPin
	}

	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(data) > 16384 || json.Unmarshal(data, &p.pin) != nil {
		return errPin
	}

	if !installationID.MatchString(p.pin.Installation) || !grantID.MatchString(p.pin.Identity.ID) || p.pin.Profile != p.name {
		return errPin
	}

	return nil
}

func readToken() (string, error) {
	var (
		data []byte
		err  error
	)

	if term.IsTerminal(0) {
		fmt.Fprint(os.Stderr, "One-time developer grant (hidden): ")

		data, err = term.ReadPassword(0)

		fmt.Fprintln(os.Stderr)
	} else {
		data, err = io.ReadAll(io.LimitReader(os.Stdin, 301))
	}

	token := strings.TrimSpace(string(data))
	if err != nil || len(data) > 300 || !validToken.MatchString(token) {
		return "", errors.New("invalid developer grant on standard input")
	}

	return token, nil
}

var validToken = regexp.MustCompile("^tgd_[A-Z2-7]{52}$")

func (p profile) pair(ctx context.Context, installation, id string) error {
	if !installationID.MatchString(installation) || !grantID.MatchString(id) {
		return errUsage
	}

	token, err := readToken()
	if err != nil {
		return err
	}

	return p.activate(ctx, installation, id, token)
}

func fingerprint(token string) [32]byte {
	return sha256.Sum256([]byte("touchgrass local binding v1:" + token))
}

func (p profile) activate(ctx context.Context, installation, id, token string) error {
	lock, err := os.Open(p.dir)
	if err != nil {
		return errPin
	}
	defer func() { _ = lock.Close() }()

	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("pairing in progress")
	}

	if _, err = os.Lstat(filepath.Join(p.dir, metadataFile)); !errors.Is(err, os.ErrNotExist) {
		if p.load() != nil || p.pin.Installation != installation {
			return errors.New("profile already bound or invalid, choose a new name")
		}
	}

	old := p.pin.Identity.ID
	p.pin = binding{Installation: installation, Profile: p.name, Checksum: fingerprint(token)}

	identity, _, err := p.exchange(ctx, token, "", nil)
	if err != nil {
		return err
	}

	if identity.ID != id || !grantID.MatchString(id) {
		return errors.New("wrong grant ID, existing pairing unchanged")
	}

	p.pin.Identity = identity
	if err = p.save(token, old); err != nil {
		return err
	}

	if old != "" && old != id {
		p.retire(old)
	}

	p.report()

	return nil
}

// Publish the selector only after the complete credential exists. Failed writes
// leave the old grant selected. Never replace a different profile's files.
func (p profile) save(token, old string) error {
	if old == p.pin.Identity.ID {
		if _, err := p.credential(); err != nil {
			return err
		}

		return p.publish()
	}

	dir := filepath.Join(p.dir, p.pin.Identity.ID)
	if err := privateDir(dir, true); err != nil {
		return err
	}

	if err := writePrivate(dir, "grant", []byte(token)); err != nil {
		return err
	}

	if err := p.publish(); err != nil {
		p.retire(p.pin.Identity.ID)
		return err
	}

	return nil
}

func (p profile) retire(id string) {
	dir := filepath.Join(p.dir, id)
	if privateDir(dir, false) != nil || os.Remove(filepath.Join(dir, "grant")) != nil {
		fmt.Fprintln(os.Stderr, "Check inactive profile credential for manual removal:", id)
		return
	}

	_ = os.Remove(dir)
}

func (p profile) publish() error {
	data, err := json.Marshal(p.pin)
	if err != nil {
		return err
	}

	return writePrivate(p.dir, metadataFile, data)
}

func writePrivate(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()

	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.New("cannot save pairing")
	}

	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func (p profile) credential() (string, error) {
	dir := filepath.Join(p.dir, p.pin.Identity.ID)
	if privateDir(dir, false) != nil || !owned(filepath.Join(dir, "grant"), 0, 0o600) {
		return "", errPin
	}

	token, err := readGrant(dir)
	if err != nil || fingerprint(token) != p.pin.Checksum {
		return "", errors.New("profile credential changed, pair again")
	}

	return token, nil
}
