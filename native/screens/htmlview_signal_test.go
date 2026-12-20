package screens

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestPageHelperProcess is not a test: it is the app side of the subprocess
// tests. It writes one page, installs the signal handler, prints the path and
// waits to be signalled.
func TestPageHelperProcess(t *testing.T) {
	if os.Getenv("TG_PAGE_HELPER") != "1" {
		return
	}
	s := newPageStore(pageRoots{xdgRuntime: os.Getenv("TG_XDG"), userCache: os.Getenv("TG_CACHE")})
	p, err := s.write(wrapPage("x"))
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(2)
	}
	s.CloseOnSignal()
	fmt.Println(p)
	time.Sleep(time.Minute)
	os.Exit(3)
}

// startHelper returns the running helper and the page it wrote.
func startHelper(t *testing.T, r pageRoots) (*exec.Cmd, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestPageHelperProcess$")
	cmd.Env = append(os.Environ(), "TG_PAGE_HELPER=1", "TG_XDG="+r.xdgRuntime, "TG_CACHE="+r.userCache)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	path := strings.TrimSpace(line)
	if err != nil || !exists(path) {
		t.Fatalf("helper said %q, %v", line, err)
	}
	return cmd, path
}

// helperRoots gives the two kinds of location a helper can write to.
func helperRoots(t *testing.T) map[string]pageRoots {
	run, cache := testRoots(t), testRoots(t)
	run.runUser = ""
	cache.xdgRuntime, cache.runUser = "", ""
	return map[string]pageRoots{"runtime": run, "cache": cache}
}

func TestPageRemovedOnSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		for where, r := range helperRoots(t) {
			t.Run(sig.String()+" "+where, func(t *testing.T) {
				if sig == syscall.SIGHUP && signal.Ignored(sig) {
					t.Skip("SIGHUP is ignored here (nohup)")
				}
				cmd, path := startHelper(t, r)
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
				var exit *exec.ExitError
				if err := cmd.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 128+int(sig) {
					t.Fatalf("exit %v, want status %d", err, 128+int(sig))
				}
				if exists(path) {
					t.Fatal("the page is still there")
				}
			})
		}
	}
}

// SIGKILL leaves the page; the next start removes it, but not while the
// writer is still running.
func TestPageSweptAfterKill(t *testing.T) {
	for where, r := range helperRoots(t) {
		t.Run(where, func(t *testing.T) {
			cmd, path := startHelper(t, r)
			newPageStore(r).Sweep()
			if !exists(path) {
				t.Fatal("swept a running instance's page")
			}
			other := newPageStore(r)
			other.Close()
			if !exists(path) {
				t.Fatal("another instance's exit removed the page")
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			cmd.Wait()
			if !exists(path) {
				t.Fatal("SIGKILL should leave the page")
			}
			newPageStore(r).Sweep()
			if exists(path) {
				t.Fatal("not swept")
			}
		})
	}
}
