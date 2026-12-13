// Command touchgrass-mcp provides the local stdio developer bridge.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/oralecarlangelo/touchgrass/internal/mcp"
)

func main() {
	check := flag.Bool("check", false, "Check the private tunnel and grant")

	flag.Parse()

	if err := mcp.Run(context.Background(), *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if *check {
		fmt.Fprintln(os.Stderr, "Touchgrass connected")
	}
}
