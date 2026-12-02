package service

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

var (
	nestPrefix = regexp.MustCompile(`^\[Nest\]\s+\d+\s+-\s+[^\r\n]*?\s+(LOG|WARN|ERROR|FATAL|DEBUG|VERBOSE)\s+\[[^\]]+\]`)
	ansiColor  = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

// ParseLogLevel honors a NestJS header before falling back to message and stream heuristics.
func ParseLogLevel(stream, line string) string {
	if strings.Contains(line, "[Nest]") {
		if prefix := nestPrefix.FindStringSubmatch(ansiColor.ReplaceAllString(line, "")); prefix != nil {
			switch prefix[1] {
			case "ERROR", "FATAL":
				return model.LogLevelError
			case "WARN":
				return model.LogLevelWarn
			case "DEBUG", "VERBOSE":
				return model.LogLevelDebug
			default:
				return model.LogLevelInfo
			}
		}
	}
	lowered := strings.ToLower(line)

	for _, marker := range errorMarkers {
		if strings.Contains(lowered, marker) {
			return model.LogLevelError
		}
	}

	for _, marker := range warnMarkers {
		if strings.Contains(lowered, marker) {
			return model.LogLevelWarn
		}
	}

	for _, marker := range debugMarkers {
		if strings.Contains(lowered, marker) {
			return model.LogLevelDebug
		}
	}

	if stream == model.LogStderr {
		return model.LogLevelWarn
	}

	return model.LogLevelInfo
}

// Level markers, ordered by severity. Short stems ("fail", "deprecat")
// cover inflections; priority order keeps "stack trace" on an error
// line at error, not debug.
var (
	errorMarkers = []string{
		"error", "exception", "fail", "fatal",
		"critical", "panic", "traceback", "unhandled",
	}
	warnMarkers  = []string{"warn", "deprecat"}
	debugMarkers = []string{"debug", "trace"}
)

// NormalizeLogLevels parses a comma-separated level filter into a set,
// rejecting unknown levels. Empty input selects everything (nil set).
func NormalizeLogLevels(raw string) (map[string]bool, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	levels := map[string]bool{}

	for part := range strings.SplitSeq(raw, ",") {
		level := strings.ToLower(strings.TrimSpace(part))

		switch level {
		case model.LogLevelError,
			model.LogLevelWarn,
			model.LogLevelInfo,
			model.LogLevelDebug:
			levels[level] = true
		case "":
			continue
		default:
			return nil, fmt.Errorf("%w: level %q (want error, warn, info, or debug)", ErrInvalidInput, part)
		}
	}

	return levels, nil
}

// withLevels stamps the parsed level on every line.
func withLevels(lines []model.LogLine) []model.LogLine {
	for i := range lines {
		lines[i].Level = ParseLogLevel(lines[i].Stream, lines[i].Line)
	}

	return lines
}
