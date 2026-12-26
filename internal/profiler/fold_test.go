package profiler

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestFold(t *testing.T) {
	t.Parallel()

	const recursive = "\t0000000000000aaa hot+0x7\n\t0ab1 hot\n\t0ab2 main\n\n"

	out, err := fold(strings.NewReader(recursive + recursive + "\tffff JS:~work /app/secret.js:44\n"))
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual([]model.ProfileStack{
		{Frames: []string{"main", "hot", "hot"}, Count: 2},
		{Frames: []string{"JS:~work"}, Count: 1},
	}, out) {
		t.Fatalf("unexpected stacks: %v", out)
	}
}

func TestUntrustedSymbols(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"0x1234", "abc123def45678", "f.0xdeadbeef", "/home/carl/secret.js", "file:///usr", "abc@site", "foo;bar", "<script>", "../..", "abc?token=xx", "[unknown]", strings.Repeat("a", 120)} {
		t.Run(s[:min(len(s), 16)], func(t *testing.T) {
			t.Parallel()

			out, err := fold(strings.NewReader("   fe2 " + s + "\n"))
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual([]model.ProfileStack{{Frames: []string{"[unknown]"}, Count: 1}}, out) {
				t.Fatalf("unexpected stacks: %v", out)
			}
		})
	}
}

func TestFoldBounds(t *testing.T) {
	t.Parallel()

	out, err := fold(strings.NewReader(strings.Repeat("    fe2 worker\n", 128)))
	if err != nil {
		t.Fatal(err)
	}

	if len(out) != 1 || len(out[0].Frames) != 64 || out[0].Frames[0] != "[unknown]" {
		t.Fatal("unbounded stack")
	}

	_, err = fold(strings.NewReader(strings.Repeat("x", 100000)))
	if err == nil {
		t.Fatal("oversized frame accepted")
	}

	empty, err := fold(strings.NewReader("# no events\n"))
	if err != nil {
		t.Fatal(err)
	}

	if len(empty) != 0 {
		t.Fatal("invented empty samples")
	}
}

func TestStackLimit(t *testing.T) {
	t.Parallel()

	var input strings.Builder
	for i := range maxStacks + 20 {
		input.WriteString("  0ab run" + strconv.Itoa(i) + "\n\n")
	}

	stacks, err := fold(strings.NewReader(input.String()))
	if err != nil || len(stacks) != maxStacks {
		t.Fatalf("stack bound: %d, %v", len(stacks), err)
	}

	last := stacks[len(stacks)-1]
	if last.Count != 21 || last.Frames[0] != unknown {
		t.Fatalf("invalid overflow: %v", last)
	}
}

func TestModuleSymbol(t *testing.T) {
	t.Parallel()

	if name := safeSymbol("example.org/team/project/internal/jobs.Run+0x3"); name != "jobs.Run" {
		t.Fatal(name)
	}
}
