// Package profiler exchanges bounded user-space CPU profiles with an optional local helper.
package profiler

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	unknown   = "[unknown]"
	maxDepth  = 64
	maxStacks = 240 // Including JSON punctuation, well below the 2 MiB result limit.
)

var (
	goFunction  = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)+(/[a-zA-Z0-9_.-]+)*/([a-zA-Z_][a-zA-Z0-9_]*\.[a-zA-Z_][a-zA-Z_0-9.]*)$`)
	instruction = regexp.MustCompile("^[[:xdigit:]]{1,16}$")
	symbol      = regexp.MustCompile("^[a-zA-Z_~$][a-zA-Z_~$.:*0-9-]{0,95}$")
	address     = regexp.MustCompile("(?i)0x[[:xdigit:]]+|[[:xdigit:]]{12,}")
)

// perf script -F ip,sym prints leaf-first call chains separated by a blank line.
// Never retain the address, symbol offset, DSO, source path, or rejected input.
func fold(r io.Reader) ([]model.ProfileStack, error) {
	// Bound parsing independently from the helper time and memory limits.
	input := &io.LimitedReader{R: r, N: 32 << 20}
	scanner := bufio.NewScanner(input)
	frames := make([]string, 0, maxDepth)
	result := make([]model.ProfileStack, 0)
	seen := make(map[string]int)
	flush := func() {
		if len(frames) == 0 {
			return
		}

		slices.Reverse(frames)

		key := strings.Join(frames, ";")
		if _, found := seen[key]; !found && len(result) >= maxStacks-1 {
			frames = []string{unknown}
			key = unknown
		}

		if i, ok := seen[key]; ok {
			result[i].Count++
		} else {
			seen[key] = len(result)
			result = append(result, model.ProfileStack{Frames: slices.Clone(frames), Count: 1})
		}

		frames = frames[:0]
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			flush()
			continue
		}

		fields := strings.Fields(line)
		if !instruction.MatchString(fields[0]) {
			continue
		}

		if len(frames) == maxDepth {
			frames[maxDepth-1] = unknown
			continue
		}

		name := unknown
		if len(fields) > 1 {
			name = strings.Clone(safeSymbol(fields[1]))
		}

		frames = append(frames, name)
	}

	if scanner.Err() != nil || input.N == 0 {
		return nil, errors.New("invalid profiler stream")
	}

	flush()

	return result, nil
}

func safeSymbol(raw string) string {
	name, _, _ := strings.Cut(raw, "+0x")
	// Go module-qualified symbols have import paths. Keep only package.function.
	if match := goFunction.FindStringSubmatch(name); match != nil {
		name = match[3]
	}

	if !symbol.MatchString(name) || address.MatchString(name) {
		return unknown
	}

	return name
}
