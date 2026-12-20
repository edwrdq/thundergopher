package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/edwrdq/thundergopher/config"
)

// TestStdio runs the built server over stdio against a temporary config, with
// the session bus pointed nowhere so no real keyring can be reached.
func TestStdio(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("relies on XDG directories and the D-Bus keyring")
	}
	bin := filepath.Join(t.TempDir(), "mcp")
	if out, err := exec.Command("go", "build", "-tags", "novulkan", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	dir, home := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", home)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(dir, "no-bus"))
	if p, err := config.Path(); err != nil || !strings.HasPrefix(p, dir) {
		t.Fatalf("config path %q is not in the temp dir: %v", p, err)
	}
	cfg := &config.Config{
		Accounts: []config.Account{{Email: "a@example.test", IMAPHost: "127.0.0.1", IMAPPort: 1}},
		MCP:      &config.MCPConfig{Accounts: []config.MCPAccount{{Email: "a@example.test", Label: "test", Drafts: true}}},
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	draft := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(bin, args...)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "create_draft", Arguments: map[string]any{
			"account": "test", "to": "b@example.test", "subject": "s", "body": "b",
		}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Content[0].(*mcp.TextContent).Text
	}

	// Without the flag the call passes the permission check and stops at the
	// keyring; with it, the call is refused.
	if got := draft(); !strings.Contains(got, "credentials") {
		t.Errorf("without -read-only: %q", got)
	}
	if got := draft("-read-only"); !strings.Contains(got, "permission denied") {
		t.Errorf("with -read-only: %q", got)
	}
	if info, err := os.Stat(filepath.Join(dir, "thundergopher", "mcp-audit.log")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("audit log: %v %v", info, err)
	}

	// The server does not start if it cannot write its log.
	logPath := filepath.Join(dir, "thundergopher", "mcp-audit.log")
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), logPath); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	if err == nil || string(out) != "thundergopher-mcp: cannot open the audit log\n" {
		t.Errorf("symlinked log: err %v, output %q", err, out)
	}
}
