package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildScriptCommandUnixPassesExtraArgsPositionally(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh execution test")
	}

	root := t.TempDir()
	marker := filepath.Join(root, "injected")
	// Attempt command injection via extraArgs; it must NOT execute `touch`.
	maliciousArg := "safe; touch " + marker + " $(touch " + marker + ")"

	cmd, err := buildScriptCommand("linux", root, `printf '%s\n'`, []string{maliciousArg})
	if err != nil {
		t.Fatalf("buildScriptCommand() error = %v", err)
	}
	if cmd.Dir != root {
		t.Fatalf("cmd.Dir = %q, want %q", cmd.Dir, root)
	}

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("cmd.Output() error = %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != maliciousArg {
		t.Fatalf("script output = %q, want literal %q", got, maliciousArg)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("injection marker file %q was created!", marker)
	}
}

func TestBuildScriptCommandWindowsEscapesMetacharacters(t *testing.T) {
	cmd, err := buildScriptCommand("windows", `C:\app`, "composer test", []string{"--filter=foo&whoami"})
	if err != nil {
		t.Fatalf("buildScriptCommand(windows) error = %v", err)
	}
	if len(cmd.Args) < 3 || cmd.Args[1] != "/C" {
		t.Fatalf("unexpected cmd.Args = %v", cmd.Args)
	}
	if !strings.Contains(cmd.Args[2], "--filter=foo^&whoami") {
		t.Fatalf("expected escaped metacharacter in %q", cmd.Args[2])
	}
}

func TestBuildScriptCommandWindowsRejectsNewlines(t *testing.T) {
	if _, err := buildScriptCommand("windows", "", "echo", []string{"ok\nwhoami"}); err == nil {
		t.Fatal("expected error for newline in Windows script argument")
	}
}

func TestRunWithExitCodeVersion(t *testing.T) {
	if code := RunWithExitCode([]string{"tusk", "version"}); code != 0 {
		t.Fatalf("RunWithExitCode(version) = %d, want 0", code)
	}
	if code := RunWithExitCode([]string{"tusk", "--version"}); code != 0 {
		t.Fatalf("RunWithExitCode(--version) = %d, want 0", code)
	}
}
