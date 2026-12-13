// Command touchgrass-mcp provides the local stdio developer bridge.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/oralecarlangelo/touchgrass/internal/mcp"
)

func main() {
	if err := mcp.Execute(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
