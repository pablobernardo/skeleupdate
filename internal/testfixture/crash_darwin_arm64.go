//go:build !ios

package testfixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// CrashReleasePolicy is the serializable policy of a synthetic install release.
// Both test binaries use InstallAssetName for its asset selector.
type CrashReleasePolicy struct {
	Product, Executable               string
	Owner, Repository, ReleaseProduct string
	PublicKey, Tag, ArtifactName      string
	MaxBytes                          int64
	Notices                           []string
}

type StagedProofFixture struct {
	Directory string
	Policy    CrashReleasePolicy
}

const (
	StagedProofInvocation = "verify-staged-proof"
	StagedProofSuccess    = "staged proof reauthorized"
)

// StartCrashChild waits for the selected test binary to stop at a crash boundary.
// The returned function verifies that the child dies from the requested SIGKILL.
func StartCrashChild(t *testing.T, binary, boundary string, fixture any) func() {
	t.Helper()
	params, err := json.Marshal(fixture)
	mustWorkspace(t, err)
	ready, signal, err := os.Pipe()
	mustWorkspace(t, err)
	defer ready.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestInstallationCrashChild$", "--", boundary)
	var output bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(params), &output, &output
	cmd.ExtraFiles = []*os.File{signal}
	err = cmd.Start()
	closeErr := signal.Close()
	mustWorkspace(t, err)
	waited := false
	wait := func() error {
		waited = true
		return cmd.Wait()
	}
	t.Cleanup(func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = wait()
		}
	})
	mustWorkspace(t, closeErr)
	var marker [1]byte
	if _, err := io.ReadFull(ready, marker[:]); err != nil || marker[0] != '!' {
		_ = cmd.Process.Kill()
		t.Fatalf("child did not reach %s: marker %q, read %v, exit %v\n%s", boundary, marker, err, wait(), &output)
	}
	return func() {
		t.Helper()
		mustWorkspace(t, cmd.Process.Kill())
		var exit *exec.ExitError
		err := wait()
		if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || ctx.Err() != nil {
			t.Fatalf("child did not die from the requested SIGKILL: %v, context %v\n%s", err, ctx.Err(), &output)
		}
	}
}

// CrashChild accepts input only from the crash test's explicit subprocess command.
func CrashChild(t *testing.T, fixture any) (boundary string, stop func() error) {
	t.Helper()
	// Only the subprocess command supplies the boundary and the readiness pipe.
	if n := len(os.Args); n < 3 || os.Args[n-2] != "--" {
		t.Skip("only run by the crash recovery tests")
	}
	boundary = os.Args[len(os.Args)-1]
	ready := os.NewFile(3, "crash readiness pipe")
	info, err := ready.Stat()
	mustWorkspace(t, err)
	if info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("crash readiness descriptor is not a pipe")
	}
	stop = func() error {
		t.Helper()
		_, err := ready.Write([]byte{'!'})
		mustWorkspace(t, err)
		mustWorkspace(t, syscall.Kill(os.Getpid(), syscall.SIGSTOP))
		t.Fatal("crash child unexpectedly resumed")
		return nil
	}
	mustWorkspace(t, json.NewDecoder(os.Stdin).Decode(fixture))
	return boundary, stop
}

func mustWorkspace(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
