package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/klauspost/compress/zstd"
	"golang.org/x/sys/unix"
)

type backupArchiver struct {
	maintenance *Maintenance
	root        *os.Root
	dir         *os.File
	cutoff      time.Time
}

func (a backupArchiver) run(ctx context.Context, names []string) error {
	if len(names) == 0 {
		return nil
	}

	info, err := a.dir.Stat()
	if err != nil {
		return fmt.Errorf("checking sqlite backup directory: %w", err)
	}

	if info.Mode().Perm()&0o022 != 0 {
		return errors.New("backup directory is writable by others")
	}

	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}

		stamp, ok := backupTime(name)
		if !ok || stamp.After(a.cutoff) || !a.clear(name, backupArchiveSuffix, backupChecksumSuffix, "-wal", "-shm", "-journal") {
			continue
		}

		done, err := a.archive(ctx, name)
		if err != nil || done {
			return err
		}
	}

	return nil
}

func (a backupArchiver) clear(name string, suffixes ...string) bool {
	for _, suffix := range suffixes {
		if _, err := a.root.Lstat(name + suffix); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}

	return true
}

// Inspect both an advisory file lock and SQLite's POSIX byte-range locks.
func (a backupArchiver) idle(file *os.File) (unix.Stat_t, bool) {
	fd := int(file.Fd())

	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 || st.Size <= 0 {
		return st, false
	}

	if st.Mode&0o777 != 0o600 || int(st.Uid) != os.Geteuid() ||
		time.Unix(st.Mtim.Unix()).After(a.cutoff) || time.Unix(st.Ctim.Unix()).After(a.cutoff) {
		return st, false
	}

	lock := unix.Flock_t{Type: unix.F_WRLCK}
	if unix.FcntlFlock(file.Fd(), unix.F_GETLK, &lock) != nil || lock.Type != unix.F_UNLCK {
		return st, false
	}

	return st, unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) == nil
}

func (a backupArchiver) archive(ctx context.Context, name string) (done bool, err error) {
	source, err := a.root.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return false, fmt.Errorf("opening sqlite backup: %w", err)
	}
	defer func() { err = errors.Join(err, source.Close()) }()

	initial, ok := a.idle(source)
	if !ok {
		return false, nil
	}

	if !a.hasSpace(initial.Size) {
		return false, errors.New("insufficient free space for verified sqlite compression")
	}

	tmp := ".compress-" + rand.Text()

	compressed, err := a.root.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, fmt.Errorf("creating compressed backup: %w", err)
	}
	defer func() { err = errors.Join(err, compressed.Close(), a.root.Remove(tmp)) }()

	digest, err := compressSnapshot(ctx, source, compressed)
	if err != nil {
		return false, err
	}

	if !a.unchanged(source, initial, name) {
		return false, errors.New("sqlite backup changed during verification")
	}

	if err := ctx.Err(); err != nil {
		return false, err
	}

	// Neither an existing archive nor an existing digest may be overwritten.
	// Interrupted publication leaves the raw snapshot intact for manual review.
	if err := a.publish(name, tmp, digest); err != nil {
		return false, err
	}

	if err := a.confirmEligible(ctx, name); err != nil {
		return false, err
	}

	if !a.unchanged(source, initial, name) || !a.sameFile(compressed, name+backupArchiveSuffix) {
		return false, errors.New("sqlite backup changed before retirement")
	}

	return true, a.retire(name)
}

func (a backupArchiver) hasSpace(size int64) bool {
	used, total := hostDisk(a.root.Name())

	return used != nil && total != nil && *total-*used-(4<<30) >= size
}

func (a backupArchiver) confirmEligible(ctx context.Context, name string) error {
	_, _, eligible, err := a.maintenance.snapshotInventory()
	if err != nil {
		return err
	}

	if !slices.Contains(eligible, name) {
		return errors.New("sqlite snapshot is now protected")
	}

	return ctx.Err()
}

func (a backupArchiver) retire(name string) error {
	if err := a.root.Remove(name); err != nil {
		return fmt.Errorf("retiring verified sqlite snapshot: %w", err)
	}

	if err := a.dir.Sync(); err != nil {
		return fmt.Errorf("syncing backup directory: %w", err)
	}

	return nil
}

func (a backupArchiver) publish(name, tmp string, digest []byte) error {
	if err := a.root.Link(tmp, name+backupArchiveSuffix); err != nil {
		return fmt.Errorf("publishing verified sqlite backup: %w", err)
	}

	if err := writeChecksum(a.root, name, digest); err != nil {
		return err
	}

	if err := a.dir.Sync(); err != nil {
		return fmt.Errorf("syncing archive publication: %w", err)
	}

	return nil
}

func (a backupArchiver) sameFile(file *os.File, name string) bool {
	original, err := file.Stat()
	if err != nil {
		return false
	}

	current, err := a.root.Lstat(name)

	return err == nil && os.SameFile(original, current)
}

func (a backupArchiver) unchanged(file *os.File, first unix.Stat_t, name string) bool {
	var last unix.Stat_t
	if unix.Fstat(int(file.Fd()), &last) != nil || first.Size != last.Size || first.Mtim != last.Mtim || first.Ctim != last.Ctim {
		return false
	}

	return a.sameFile(file, name) && a.clear(name, "-wal", "-shm", "-journal")
}

func writeChecksum(root *os.Root, name string, digest []byte) (err error) {
	sum, err := root.OpenFile(name+backupChecksumSuffix, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("creating sqlite backup checksum: %w", err)
	}
	defer func() { err = errors.Join(err, sum.Close()) }()

	if _, err := fmt.Fprintf(sum, "%x  %s\n", digest, name); err != nil {
		return fmt.Errorf("writing sqlite backup checksum: %w", err)
	}

	return sum.Sync()
}

func compressSnapshot(ctx context.Context, source, archive *os.File) ([]byte, error) {
	writer, err := zstd.NewWriter(archive, zstd.WithEncoderConcurrency(1), zstd.WithEncoderLevel(zstd.SpeedFastest))
	if err != nil {
		return nil, fmt.Errorf("creating sqlite compressor: %w", err)
	}

	original := sha256.New()

	size, err := copySnapshot(ctx, writer, io.TeeReader(source, original))
	if err := errors.Join(err, writer.Close(), archive.Sync()); err != nil {
		return nil, fmt.Errorf("compressing sqlite snapshot: %w", err)
	}

	info, err := archive.Stat()
	if err != nil {
		return nil, fmt.Errorf("checking compressed snapshot: %w", err)
	}

	if info.Size() >= size {
		return nil, errors.New("sqlite compression did not save space")
	}

	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewinding compressed snapshot: %w", err)
	}

	decoder, err := zstd.NewReader(archive, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
	if err != nil {
		return nil, fmt.Errorf("opening compressed snapshot: %w", err)
	}
	defer decoder.Close()

	restored := sha256.New()

	n, err := copySnapshot(ctx, restored, io.LimitReader(decoder, size+1))
	if err != nil {
		return nil, fmt.Errorf("verifying compressed snapshot: %w", err)
	}

	if n != size || !bytes.Equal(original.Sum(nil), restored.Sum(nil)) {
		return nil, errors.New("sqlite archive checksum mismatch")
	}

	return original.Sum(nil), nil
}

func copySnapshot(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 128<<10)

	var total int64

	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}

		n, err := src.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])

			total += int64(written)
			if writeErr != nil {
				return total, writeErr
			}

			if written != n {
				return total, io.ErrShortWrite
			}
		}

		if errors.Is(err, io.EOF) {
			return total, nil
		}

		if err != nil {
			return total, err
		}
	}
}
