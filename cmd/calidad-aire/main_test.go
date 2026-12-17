package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AbrahamCete/calidad-aire-cli/internal/cli"
)

func TestM10ExplicitBlankBaseURLFailsClosedWithoutNetwork(t *testing.T) {
	for _, val := range []string{"", "   "} {
		var out, errBuf bytes.Buffer
		lookup := func(key string) (string, bool) {
			if key == "CALIDAD_AIRE_BASE_URL" {
				return val, true
			}
			return "", false
		}
		code := runMain(context.Background(), []string{"stations"}, lookup, strings.NewReader(""), &out, &errBuf)
		if code != cli.ExitUsage {
			t.Fatalf("M10 regression for %q: got exit %d, want %d (stderr=%q)", val, code, cli.ExitUsage, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "CALIDAD_AIRE_BASE_URL must not be empty") {
			t.Fatalf("unexpected stderr for %q: %q", val, errBuf.String())
		}
	}
}

func TestM11ClosedStdoutPipeExits1InsteadOfSIGPIPE(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGPIPE closed-pipe test is Unix-specific")
	}
	bin := filepath.Join(t.TempDir(), "calidad-aire-test")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	// Close read end immediately so writing to stdout triggers EPIPE / SIGPIPE.
	_ = r.Close()
	defer w.Close()

	var stderr bytes.Buffer
	cmd := exec.Command(bin, "version")
	cmd.Stdout = w
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		t.Fatal("expected non-zero exit on closed stdout pipe")
	}
	var exitErr *exec.ExitError
	if !isExitError(err, &exitErr) {
		t.Fatalf("expected *exec.ExitError, got %T: %v", err, err)
	}
	if exitErr.ExitCode() != cli.ExitUpstream {
		t.Fatalf("M11 regression: expected exit code %d on closed stdout pipe, got %d (stderr=%q)", cli.ExitUpstream, exitErr.ExitCode(), stderr.String())
	}
	if !strings.Contains(stderr.String(), `"error"`) {
		t.Fatalf("expected structured JSON error on stderr, got %q", stderr.String())
	}
}

func isExitError(err error, target **exec.ExitError) bool {
	if ee, ok := err.(*exec.ExitError); ok {
		*target = ee
		return true
	}
	return false
}
