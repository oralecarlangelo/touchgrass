package service

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/oralecarlangelo/touchgrass/internal/docker"
	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	// envFileAdapterScript is the shipped privileged read/write adapter.
	envFileAdapterScript = "env-file.sh"
	// labelComposeConfigFiles lists the compose files a container came from.
	labelComposeConfigFiles = "com.docker.compose.project.config_files"
	// maxComposeFileBytes bounds one scanned compose file.
	maxComposeFileBytes = 1 << 20
	// envSourceCompose marks a candidate found in a compose env_file entry.
	envSourceCompose = "compose env_file"
	// envSourceDotEnv marks the compose directory's own .env file.
	envSourceDotEnv = "compose directory .env"
	// envSourceManual marks a path the caller supplied.
	envSourceManual = "given path"
)

// composeFileNames are the default compose file names in a project dir.
var composeFileNames = []string{
	"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml",
	"docker-compose.prod.yml", "docker-compose.prod.yaml", "compose.prod.yaml", "compose.prod.yml",
}

// composeVarPattern matches ${VAR}, ${VAR:-default} and ${VAR-default}.
var composeVarPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([^}]*))?\}`)

// EnvCandidate is one env file the detector found.
type EnvCandidate struct {
	Path     string `json:"path"`
	Source   string `json:"source"`
	Exists   bool   `json:"exists"`
	Readable bool   `json:"readable"`
	Writable bool   `json:"writable"`
	Owner    string `json:"owner,omitempty"`
	Mode     string `json:"mode,omitempty"`
}

// EnvDetection is a proposed env block with the evidence behind it and the
// one-time host steps it needs. Nothing is saved or installed by detection.
type EnvDetection struct {
	Candidates []EnvCandidate   `json:"candidates"`
	Suggested  *model.EnvConfig `json:"suggested"`
	Setup      []string         `json:"setup"`
	Warnings   []string         `json:"warnings"`
}

// DetectEnv proposes an env target for a service: the compose env_file of
// its containers (variables expanded from the project's .env), else the
// project's .env, else path when given. Unreadable targets get a config
// using the shipped env-file.sh adapter and the exact sudoers grant.
func (o *Onboarding) DetectEnv(ctx context.Context, id, path string) (EnvDetection, error) {
	def, err := o.services.Get(ctx, id)
	if err != nil {
		return EnvDetection{}, fmt.Errorf("loading service: %w", err)
	}

	detection := EnvDetection{Candidates: []EnvCandidate{}, Setup: []string{}, Warnings: []string{}}

	if path != "" {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return EnvDetection{}, fmt.Errorf("%w: path %q must be an absolute, clean file path", ErrInvalidInput, path)
		}

		detection.Candidates = append(detection.Candidates, inspectEnvCandidate(path, envSourceManual))
	} else {
		detection.Candidates, detection.Warnings = o.composeEnvCandidates(ctx, def)
	}

	if len(detection.Candidates) == 0 {
		detection.Warnings = append(detection.Warnings,
			"no env file found; pass the path of the file the containers load")

		return detection, nil
	}

	o.suggestEnv(&detection, def, detection.Candidates[0])

	return detection, nil
}

// composeEnvCandidates scans the service's compose files for env_file
// entries, falling back to the project's .env.
func (o *Onboarding) composeEnvCandidates(ctx context.Context, def model.Service) ([]EnvCandidate, []string) {
	warnings := []string{}
	files := o.composeFiles(ctx, def)
	vars := readDotEnvVars(filepath.Join(def.ComposeDir, ".env"))
	candidates := []EnvCandidate{}
	seen := map[string]bool{}
	unreadable := false

	for _, file := range files {
		data, err := readBounded(file)
		if err != nil {
			unreadable = true
			warnings = append(warnings, fmt.Sprintf("cannot read compose file %s: %v", file, rootCause(err)))

			continue
		}

		for _, raw := range scanEnvFiles(data) {
			resolved := expandComposeVars(raw, vars)
			if resolved == "" || strings.Contains(resolved, "$") {
				warnings = append(warnings, fmt.Sprintf("cannot resolve env_file %q in %s", raw, file))

				continue
			}

			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(filepath.Dir(file), resolved)
			}

			resolved = filepath.Clean(resolved)
			if seen[resolved] {
				continue
			}

			seen[resolved] = true
			candidates = append(candidates, inspectEnvCandidate(resolved, envSourceCompose))
		}
	}

	// The project .env is only a fallback when every compose file was read
	// and none names an env_file: with an unreadable compose file the real
	// env_file is unknown, and the project .env (compose variables, not the
	// containers' environment) would be a confident wrong answer.
	if len(candidates) == 0 && unreadable {
		warnings = append(warnings, "the env_file is unknown because a compose file is unreadable; pass its path")

		return candidates, warnings
	}

	if len(candidates) == 0 && def.ComposeDir != "" {
		dotEnv := inspectEnvCandidate(filepath.Join(def.ComposeDir, ".env"), envSourceDotEnv)
		if dotEnv.Readable {
			candidates = append(candidates, dotEnv)
		}
	}

	return candidates, warnings
}

// composeFiles lists the compose files to scan: the config_files label of
// the service's containers, else the default names in its compose dir.
func (o *Onboarding) composeFiles(ctx context.Context, def model.Service) []string {
	files := []string{}
	seen := map[string]bool{}
	add := func(path string) {
		if path != "" && !seen[path] {
			seen[path] = true
			files = append(files, path)
		}
	}

	if o.docker != nil {
		if containers, err := o.docker.List(ctx); err == nil {
			for _, container := range containers {
				if container.Labels[docker.LabelComposeProject] != def.ComposeProject {
					continue
				}

				for file := range strings.SplitSeq(container.Labels[labelComposeConfigFiles], ",") {
					add(strings.TrimSpace(file))
				}
			}
		}
	}

	if len(files) > 0 || def.ComposeDir == "" {
		return files
	}

	for _, name := range composeFileNames {
		path := filepath.Join(def.ComposeDir, name)
		if _, err := os.Stat(path); err == nil || !errors.Is(err, fs.ErrNotExist) {
			add(path)
		}
	}

	return files
}

// suggestEnv fills the proposed env block for the chosen candidate.
func (o *Onboarding) suggestEnv(detection *EnvDetection, def model.Service, chosen EnvCandidate) {
	suggested := model.EnvConfig{
		Target: model.EnvTarget{Path: chosen.Path, Owner: chosen.Owner, Mode: chosen.Mode},
	}

	if chosen.Exists && chosen.Mode == "" {
		detection.Warnings = append(detection.Warnings,
			chosen.Path+" is not visible to this user, so owner and mode are unknown; the adapter keeps the existing ones")
	}

	if strings.ContainsAny(chosen.Path, " \t") {
		detection.Warnings = append(detection.Warnings,
			"the path contains whitespace; env commands are split on whitespace, so use a path without spaces")
	}

	if chosen.Readable && chosen.Writable {
		detection.Suggested = &suggested

		return
	}

	adapter := filepath.Join(o.scriptsDir, envFileAdapterScript)
	suggested.ReadCmd = "sudo -n " + adapter + " read " + chosen.Path
	suggested.WriteCmd = "sudo -n " + adapter + " write " + chosen.Path
	detection.Suggested = &suggested

	if checkExecutable(adapter) != nil {
		detection.Setup = append(detection.Setup,
			"sudo install -o root -g root -m 0755 scripts/deploy/"+envFileAdapterScript+" "+adapter)
	}

	runAs := "touchgrass"
	if current, err := user.Current(); err == nil && current.Username != "" && current.Username != "root" {
		runAs = current.Username
	}

	grant := fmt.Sprintf("%s ALL=(root) NOPASSWD: %s read %s, %s write %s", runAs, adapter, chosen.Path, adapter, chosen.Path)
	sudoers := "/etc/sudoers.d/touchgrass-env-" + def.ID
	detection.Setup = append(detection.Setup,
		fmt.Sprintf("printf '%%s\\n' %s | sudo tee %s.new >/dev/null", strconv.Quote(grant), sudoers),
		fmt.Sprintf("sudo visudo -cf %s.new && sudo chmod 0440 %s.new && sudo mv %s.new %s", sudoers, sudoers, sudoers, sudoers),
	)
}

// inspectEnvCandidate reports what this process can see of path.
func inspectEnvCandidate(path, source string) EnvCandidate {
	candidate := EnvCandidate{Path: path, Source: source}

	info, err := os.Stat(path)
	switch {
	case err == nil:
		candidate.Exists = true
		candidate.Mode = fmt.Sprintf("%04o", info.Mode().Perm())
		candidate.Owner = fileOwner(info)
	case errors.Is(err, fs.ErrNotExist):
		return candidate
	default:
		// Not visible: assume it exists (fail closed) with unknown attributes.
		candidate.Exists = true

		return candidate
	}

	candidate.Readable = syscall.Access(path, accessRead) == nil
	candidate.Writable = syscall.Access(filepath.Dir(path), accessWrite) == nil &&
		syscall.Access(path, accessWrite) == nil

	return candidate
}

// accessRead and accessWrite are the access(2) mode bits.
const (
	accessRead  = 0x4
	accessWrite = 0x2
)

// fileOwner renders user:group for info, or "" when unavailable.
func fileOwner(info fs.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}

	owner := strconv.FormatUint(uint64(stat.Uid), 10)
	if found, err := user.LookupId(owner); err == nil {
		owner = found.Username
	}

	group := strconv.FormatUint(uint64(stat.Gid), 10)
	if found, err := user.LookupGroupId(group); err == nil {
		group = found.Name
	}

	return owner + ":" + group
}

// scanEnvFiles extracts env_file values from compose YAML text: the scalar
// form, the list form, and the long form's `path:` entries. It is a line
// scanner, not a YAML parser, so anchors and merges are covered by reading
// every env_file block wherever it appears.
func scanEnvFiles(data []byte) []string {
	found := []string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	inBlock, blockIndent := false, 0

	for scanner.Scan() {
		line := stripYAMLComment(scanner.Text())
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))

		if trimmed == "" {
			continue
		}

		if inBlock {
			if indent > blockIndent || (indent == blockIndent && strings.HasPrefix(trimmed, "-")) {
				if value := envFileListValue(trimmed); value != "" {
					found = append(found, value)
				}

				continue
			}

			inBlock = false
		}

		key, value, ok := strings.Cut(trimmed, ":")
		if !ok || strings.TrimSpace(key) != "env_file" {
			continue
		}

		value = unquoteYAML(strings.TrimSpace(value))
		if value == "" {
			inBlock, blockIndent = true, indent

			continue
		}

		found = append(found, envFileInlineValues(value)...)
	}

	return found
}

// envFileInlineValues reads a scalar or [flow, list] env_file value.
func envFileInlineValues(value string) []string {
	if !strings.HasPrefix(value, "[") {
		return []string{value}
	}

	values := []string{}

	for item := range strings.SplitSeq(strings.Trim(value, "[]"), ",") {
		if item = unquoteYAML(strings.TrimSpace(item)); item != "" {
			values = append(values, item)
		}
	}

	return values
}

// envFileListValue reads one entry of an env_file block list.
func envFileListValue(trimmed string) string {
	item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))

	if key, value, ok := strings.Cut(item, ":"); ok {
		if strings.TrimSpace(key) != "path" {
			return ""
		}

		item = value
	}

	return unquoteYAML(strings.TrimSpace(item))
}

// stripYAMLComment drops a trailing # comment outside quotes.
func stripYAMLComment(line string) string {
	quote := rune(0)

	for i, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
		case quote == 0 && r == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i]
		}
	}

	return line
}

// unquoteYAML removes one pair of surrounding quotes.
func unquoteYAML(value string) string {
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		return value[1 : len(value)-1]
	}

	return value
}

// expandComposeVars resolves ${VAR}, ${VAR:-default} and ${VAR-default}
// from vars; an unset variable without a default stays unexpanded.
func expandComposeVars(raw string, vars map[string]string) string {
	return composeVarPattern.ReplaceAllStringFunc(raw, func(match string) string {
		parts := composeVarPattern.FindStringSubmatch(match)
		if value, ok := vars[parts[1]]; ok && value != "" {
			return value
		}

		if strings.Contains(match, "-") {
			return parts[2]
		}

		return match
	})
}

// readDotEnvVars reads simple KEY=VALUE lines from a compose .env file.
// Values are only used to resolve env_file paths and are never returned.
func readDotEnvVars(path string) map[string]string {
	vars := map[string]string{}

	data, err := readBounded(path)
	if err != nil {
		return vars
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "export ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if key, value, ok := strings.Cut(line, "="); ok {
			vars[strings.TrimSpace(key)] = unquoteYAML(strings.TrimSpace(value))
		}
	}

	return vars
}

// readBounded reads a small text file.
func readBounded(path string) ([]byte, error) {
	file, err := os.Open(path) //nolint:gosec // admin-configured compose locations, read for paths only.
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}

	data, readErr := readLimited(file, maxComposeFileBytes)

	if err := file.Close(); err != nil && readErr == nil {
		readErr = fmt.Errorf("closing %s: %w", path, err)
	}

	return data, readErr
}

// readLimited reads at most limit bytes.
func readLimited(file *os.File, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file.Name(), err)
	}

	return data, nil
}

// rootCause shortens an os error to its final cause for warnings.
func rootCause(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err
	}

	return err
}
