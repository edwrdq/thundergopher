package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// These tests are the first send guard: the server cannot send mail because no
// code able to is linked into it.

const module = "github.com/edwrdq/thundergopher"

var allowedInternal = []string{
	module + "/cmd/thundergopher-mcp",
	module + "/cmd/thundergopher-mcp/internal/audit",
	module + "/cmd/thundergopher-mcp/internal/imapx",
	module + "/cmd/thundergopher-mcp/internal/mailtext",
	module + "/cmd/thundergopher-mcp/internal/server",
	module + "/config",
}

// forbidden reports whether an import path must not be part of the server.
func forbidden(pkg string) bool {
	switch {
	case pkg == "net/smtp", strings.HasPrefix(pkg, "github.com/emersion/go-smtp"):
		return true
	case strings.HasPrefix(pkg, "github.com/wailsapp/"):
		return true
	case pkg == module || strings.HasPrefix(pkg, module+"/"):
		return !slices.Contains(allowedInternal, pkg)
	}
	return false
}

func TestDependencies(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-tags", "novulkan", "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	seen := map[string]bool{}
	for _, pkg := range strings.Fields(string(out)) {
		seen[pkg] = true
		if forbidden(pkg) {
			t.Errorf("forbidden dependency %s", pkg)
		}
	}
	for _, pkg := range allowedInternal {
		if !seen[pkg] {
			t.Errorf("expected dependency %s is missing: the list is broken or stale", pkg)
		}
	}
}

func TestBinarySymbols(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mcp")
	if out, err := exec.Command("go", "build", "-tags", "novulkan", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command("go", "tool", "nm", bin).Output()
	if err != nil {
		t.Fatalf("go tool nm: %v", err)
	}
	banned := []string{
		"net/smtp.", "github.com/emersion/go-smtp", "github.com/wailsapp/",
		module + "/mail.", module + "/core.", module + "/native/",
	}
	sawConfig := false
	for _, line := range strings.Split(string(out), "\n") {
		sawConfig = sawConfig || strings.Contains(line, module+"/config.")
		for _, b := range banned {
			if strings.Contains(line, b) {
				t.Errorf("forbidden symbol: %s", line)
			}
		}
	}
	if !sawConfig {
		t.Fatal("no config symbols found: the symbol listing is broken")
	}
}

// TestSources rejects code that would talk SMTP by hand or accept connections.
func TestSources(t *testing.T) {
	listeners := []string{
		"Listen", "ListenTCP", "ListenUnix", "ListenPacket", "ListenUDP", "ListenTLS", "ListenConfig",
		"ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS", "ServeMux", "NewServeMux", "Handle", "HandleFunc",
		"NewSSEHandler", "NewStreamableHTTPHandler", "SSEHandler", "StreamableServerTransport", "SSEServerTransport",
	}
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files++
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				if strings.HasPrefix(strings.ToUpper(n.Name), "SMTP") {
					t.Errorf("%s: identifier %s", fset.Position(n.Pos()), n.Name)
				}
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					break
				}
				s, err := strconv.Unquote(n.Value)
				if err != nil {
					t.Errorf("%s: %v", fset.Position(n.Pos()), err)
				}
				for _, cmd := range []string{"MAIL FROM", "RCPT TO"} {
					if strings.Contains(strings.ToUpper(s), cmd) {
						t.Errorf("%s: literal contains %s", fset.Position(n.Pos()), cmd)
					}
				}
			case *ast.SelectorExpr:
				if slices.Contains(listeners, n.Sel.Name) {
					t.Errorf("%s: %s accepts connections", fset.Position(n.Pos()), n.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 6 {
		t.Fatalf("only %d files scanned: the walk is broken", files)
	}
}
