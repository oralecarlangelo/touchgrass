package profiler

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const perfBin = "/usr/bin/perf"

// Stream raw samples directly to perf script. Never write perf.data, cache
// build IDs, invoke a shell or offer user-controlled arguments.
func sample(ctx context.Context, path string) ([]model.ProfileStack, error) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()

	record := perf(ctx, "record", "-a", "-e", "cpu-clock:u", "-G", path,
		"--call-graph", "fp", "--user-callchains", "-F", "49", "-m", "8",
		"--no-buildid", "--no-buildid-cache", "-o", "-", "--", "/bin/sleep", "15")
	script := perf(ctx, "script", "-i", "-", "--no-demangle", "-F", "ip,sym")

	return pipeline(record, script, cancel)
}

func pipeline(record, script *exec.Cmd, cancel context.CancelFunc) ([]model.ProfileStack, error) {
	stream, err := record.StdoutPipe()
	if err != nil {
		return nil, ErrUnavailable
	}

	script.Stdin = stream

	frames, err := script.StdoutPipe()
	if err != nil {
		return nil, ErrUnavailable
	}

	if err := script.Start(); err != nil {
		return nil, ErrUnavailable
	}

	if err := record.Start(); err != nil {
		cancel()

		_ = script.Wait()

		return nil, ErrUnavailable
	}

	stacks, foldErr := fold(frames)
	if foldErr != nil {
		cancel()
	}

	scriptErr := script.Wait()
	if scriptErr != nil {
		cancel()
	}

	recordErr := record.Wait()
	if foldErr != nil || scriptErr != nil || recordErr != nil {
		return nil, ErrUnavailable
	}

	return stacks, nil
}

func perf(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, perfBin, args...) //nolint:gosec // Fixed argument lists and an allowlisted cgroup path from procstats.Resolve.
	cmd.Env = []string{"LANG=C", "HOME=/nonexistent", "PATH=/usr/bin:/bin", "PERF_CONFIG_NOSYSTEM=1", "PERF_CONFIG_NOGLOBAL=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Kill the recorder's sleep child along with the recorder.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}

		return err
	}

	return cmd
}
