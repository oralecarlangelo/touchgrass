package profiler

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/oralecarlangelo/touchgrass/internal/model"
	"github.com/oralecarlangelo/touchgrass/internal/procstats"
)

// Serve runs once per accepted systemd socket. A missing reply indicates failure.
// The helper never forwards perf output, command errors or rejected input.
func Serve(socket *os.File) error {
	conn, err := net.FileConn(socket)
	if err != nil {
		return ErrUnavailable
	}
	defer closeConn(conn)

	peer, ok := conn.(*net.UnixConn)
	if !ok || !authorized(peer, socketPath) {
		return ErrUnavailable
	}

	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return ErrUnavailable
	}

	reader := bufio.NewReaderSize(conn, 256)

	line, err := reader.ReadSlice('\n')
	if err != nil || reader.Buffered() != 0 {
		return ErrUnavailable
	}

	var req request
	if json.Unmarshal(line, &req) != nil || !targetID.MatchString(req.ID) {
		return ErrUnavailable
	}

	if err := conn.SetDeadline(time.Now().Add(captureBudget)); err != nil {
		return ErrUnavailable
	}

	ctx, cancel := context.WithTimeout(context.Background(), captureBudget)
	defer cancel()

	go func() {
		// Further input and peer disconnect both terminate the request.
		_, _ = reader.ReadByte()

		cancel()
	}()

	result, err := respond(ctx, req)
	if err != nil || ctx.Err() != nil {
		return ErrUnavailable
	}

	return json.NewEncoder(conn).Encode(result)
}

// Require the owner of the systemd-managed socket, even when run as root.
func authorized(conn *net.UnixConn, path string) bool {
	var st unix.Stat_t
	if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFSOCK || st.Mode&0o077 != 0 {
		return false
	}

	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}

	var ok bool

	err = raw.Control(func(fd uintptr) {
		cred, credErr := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		ok = credErr == nil && cred.Uid == st.Uid
	})

	return err == nil && ok
}

func respond(ctx context.Context, req request) ([]model.ProfileStack, error) {
	path, gen, err := procstats.Resolve(req.ID)
	if err != nil || !available(path) {
		return nil, ErrUnavailable
	}

	if req.Generation == "" {
		return []model.ProfileStack{}, nil
	}

	if req.Generation != gen {
		return nil, ErrUnavailable
	}

	// Socket activation may process readiness checks alongside a capture.
	// Lock the installed helper inode so two captures cannot run together.
	lock, err := unix.Open("/proc/self/exe", unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = unix.Close(lock) }()

	if unix.Flock(lock, unix.LOCK_EX|unix.LOCK_NB) != nil {
		return nil, ErrUnavailable
	}

	result, err := sample(ctx, path)
	if err != nil {
		return nil, ErrUnavailable
	}

	current, err := procstats.Generation(req.ID)
	if err != nil || current != gen {
		return nil, ErrUnavailable
	}

	return result, nil
}

// Probe the disabled cgroup-scoped user-mode event on CPU 0 without recording.
// A successful probe doesn't guarantee that the target has usable symbols.
func available(path string) bool {
	if unix.Access(perfBin, unix.X_OK) != nil {
		return false
	}

	cg, err := unix.Open(filepath.Join("/sys/fs/cgroup", path), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}

	attr := unix.PerfEventAttr{
		Type:   unix.PERF_TYPE_SOFTWARE,
		Config: unix.PERF_COUNT_SW_CPU_CLOCK,
		Bits:   unix.PerfBitDisabled | unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv | unix.PerfBitExcludeCallchainKernel,
	}
	event, err := unix.PerfEventOpen(&attr, cg, 0, -1, unix.PERF_FLAG_PID_CGROUP|unix.PERF_FLAG_FD_CLOEXEC)
	closed := unix.Close(cg) == nil

	if err != nil {
		return false
	}

	return unix.Close(event) == nil && closed
}
