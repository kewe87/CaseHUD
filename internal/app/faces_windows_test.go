package app

import (
	"io"
	"os"
	"os/exec"
	"testing"
)

// The test's own process and a child it starts itself; no other process is
// looked at.
func TestProcessAlive(t *testing.T) {
	if os.Getenv("CASEHUD_FACE_CHILD") != "" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	if !processAlive(os.Getpid()) {
		t.Fatal("this process is reported as gone")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessAlive$")
	cmd.Env = append(os.Environ(), "CASEHUD_FACE_CHILD=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	alive := processAlive(pid)
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if !alive {
		t.Fatal("a running child is reported as gone")
	}
	if processAlive(pid) {
		t.Fatal("an ended child is reported as running")
	}
}
