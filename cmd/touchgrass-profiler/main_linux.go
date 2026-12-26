// Command touchgrass-profiler handles one systemd-activated local CPU profile.
package main

import (
	"os"

	"github.com/oralecarlangelo/touchgrass/internal/profiler"
)

func main() {
	if err := profiler.Serve(os.Stdin); err != nil {
		os.Exit(1)
	}
}
