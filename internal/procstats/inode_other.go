//go:build !linux && !darwin

package procstats

import "os"

func inode(os.FileInfo) uint64 { return 0 }
