//go:build memdrive

// Memory measurement driver. Enabled by THUNDERGOPHER_MEMDRIVE=<file> (or "-"
// for stderr). It only opens and closes messages (Open peeks, nothing is
// marked read) and writes numbers only.
//
//	THUNDERGOPHER_MEMDRIVE_PROF=<dir>  also write a heap profile per checkpoint
//	                                   and a CPU profile per scroll test
//	THUNDERGOPHER_MEMDRIVE_FREEOS=1    debug.FreeOSMemory before each checkpoint
//	THUNDERGOPHER_MEMDRIVE_SCROLL=<n>  scroll positions per message (default 0)
//	THUNDERGOPHER_MEMDRIVE_EXIT=1      close the window when done
//	THUNDERGOPHER_MEMDRIVE_BODYKB=<n>  with -demo only: synthetic bodies of n KB
//	THUNDERGOPHER_MEMDRIVE_HTML=<how>  with _BODYKB: every message is an HTML
//	                                   newsletter, shown as "plain" text or in
//	                                   the HTML "view"
//	THUNDERGOPHER_MEMDRIVE_PAUSE=<d>   wait d after each checkpoint line, so an
//	                                   outside tool can read /proc/<pid>/smaps
//	THUNDERGOPHER_MEMDRIVE_UNICODE=1   with -demo only: emoji and CJK in the
//	                                   subjects and bodies
//	THUNDERGOPHER_FONTOPT=<name>       fallback font variant (see fontOptions);
//	                                   works without THUNDERGOPHER_MEMDRIVE
//	THUNDERGOPHER_MEMDRIVE_FULLSCREEN=1  cover the whole output
//	THUNDERGOPHER_MEMDRIVE_SCROLLTEST=<d>  after "inbox", scroll the list for d,
//	                                   then open the first message and scroll it
//	                                   for d, one step per frame, and stop. Best
//	                                   with _BODYKB, for something to scroll
//	THUNDERGOPHER_MEMDRIVE_LIST=1      after "inbox", report the size of the list
//	                                   and of each account's inbox (counts and
//	                                   bytes only; fetches the other inboxes)
//
// Every checkpoint has a line "<label> buffers": private memory without the
// pages of mapped files, frame times since the previous checkpoint, processor time so far, and the memory USS leaves out (GPU buffers from
// drm-resident in /proc/self/fdinfo, and the full size of wl_shm buffers).
//
// The window must stay visible: the driver advances on frames. A Wayland
// compositor sends no frames to a covered or minimised window; X11 does not
// have that limit, so prefer running with WAYLAND_DISPLAY unset.
//
// A run that gives up writes a last line "failed <reason>" to the output. A
// window that was covered or minimised from launch leaves a file holding only
// "failed no frame for 60 s; keep the window visible".
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/system"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/screens"
)

// fontOptions are the variants THUNDERGOPHER_FONTOPT selects. "before" is the
// behaviour without any of the memory changes; "" or "default" is the app's.
var fontOptions = map[string]fonts.Options{
	"":              fonts.DefaultOptions,
	"default":       fonts.DefaultOptions,
	"before":        {HeapTables: true},
	"freeonce":      {HeapTables: true, Free: fonts.FreeFirst},
	"freeeach":      {HeapTables: true, Free: fonts.FreeEach},
	"mmap":          {},
	"mmap-freeonce": {Free: fonts.FreeFirst},
	"mmap-freeeach": {Free: fonts.FreeEach},
}

// A finer heap profile than the default 512 KB sampling.
func init() {
	if os.Getenv("THUNDERGOPHER_MEMDRIVE") != "" {
		runtime.MemProfileRate = 16 << 10
	}
}

var frameW, frameH, framePxPerDp atomic.Int64

// frameStep, when set, scrolls a little at the start of every frame, and the
// window then draws without a pause. Used on the frame goroutine only.
var (
	frameStep  func(px int)
	frameSteps int
)

// memFrame records the window's real size in pixels.
func memFrame(e app.FrameEvent) {
	frameStart()
	if frameStep != nil {
		px := 12 // down for a while, then up again
		if frameSteps/120%2 == 1 {
			px = -px
		}
		frameSteps++
		frameStep(px)
	} else {
		frameSteps = 0
	}
	frameW.Store(int64(e.Size.X))
	frameH.Store(int64(e.Size.Y))
	framePxPerDp.Store(int64(e.Metric.PxPerDp * 1000))
}

func startMemDrive(win *app.Window, a *screens.App) {
	o, ok := fontOptions[os.Getenv("THUNDERGOPHER_FONTOPT")]
	if !ok {
		log.Fatal("memdrive: unknown THUNDERGOPHER_FONTOPT")
	}
	a.Env.Fallback.Configure(o)
	path := os.Getenv("THUNDERGOPHER_MEMDRIVE")
	if path == "" {
		return
	}
	var out io.Writer = os.Stderr
	if path != "-" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			log.Fatal(err)
		}
		out = f
	}
	if kb, _ := strconv.Atoi(os.Getenv("THUNDERGOPHER_MEMDRIVE_BODYKB")); kb > 0 {
		a.MemSynth(kb, os.Getenv("THUNDERGOPHER_MEMDRIVE_HTML") != "")
	}
	if os.Getenv("THUNDERGOPHER_MEMDRIVE_UNICODE") == "1" {
		a.MemUnicode()
	}
	if os.Getenv("THUNDERGOPHER_MEMDRIVE_FULLSCREEN") == "1" {
		win.Option(app.Fullscreen.Option())
	}
	go drive(win, a, out)
}

// How long the driver waits, and how it gives up. Variables so tests can
// shorten the waits and keep the process alive.
var (
	frameTimeout = 60 * time.Second
	loadTimeout  = 60 * time.Second
	exit         = os.Exit
)

// fail records reason in the output as well as on stderr, so that an output
// file never ends without saying why, then exits.
func fail(out io.Writer, reason string) {
	fmt.Fprintf(out, "failed %s\n", reason)
	log.Print("memdrive: " + reason)
	exit(1)
}

// onFrame runs fn on the frame goroutine and waits for it.
func onFrame(a *screens.App, out io.Writer, fn func()) {
	done := make(chan struct{})
	a.MemDo(func() { fn(); close(done) })
	select {
	case <-done:
	case <-time.After(frameTimeout):
		fail(out, "no frame for 60 s; keep the window visible")
	}
}

func waitFor(a *screens.App, out io.Writer, cond func() bool) bool {
	for end := time.Now().Add(loadTimeout); time.Now().Before(end); {
		var ok bool
		onFrame(a, out, func() { ok = cond() })
		if ok {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func drive(win *app.Window, a *screens.App, out io.Writer) {
	prof := os.Getenv("THUNDERGOPHER_MEMDRIVE_PROF")
	freeos := os.Getenv("THUNDERGOPHER_MEMDRIVE_FREEOS") == "1"
	scroll, _ := strconv.Atoi(os.Getenv("THUNDERGOPHER_MEMDRIVE_SCROLL"))
	failed, textBytes, chunks := 0, 0, 0
	opened := 0
	pause, _ := time.ParseDuration(os.Getenv("THUNDERGOPHER_MEMDRIVE_PAUSE"))

	checkpoint := func(label string) {
		if freeos {
			debug.FreeOSMemory()
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		r := smaps()
		fmt.Fprintf(out, "%s freeos=%t opened=%d failed=%d textKB=%d chunks=%d USS_kB=%d PSS_kB=%d RSS_kB=%d GoHeapRSS_kB=%d HeapAlloc_kB=%d HeapInuse_kB=%d HeapIdle_kB=%d HeapReleased_kB=%d Sys_kB=%d TotalAlloc_kB=%d NextGC_kB=%d NumGC=%d StackInuse_kB=%d W=%d H=%d PxPerDpMilli=%d\n",
			label, freeos, opened, failed, textBytes>>10, chunks, r.uss, r.pss, r.rss, r.goheap,
			ms.HeapAlloc>>10, ms.HeapInuse>>10, ms.HeapIdle>>10, ms.HeapReleased>>10, ms.Sys>>10, ms.TotalAlloc>>10, ms.NextGC>>10, ms.NumGC, ms.StackInuse>>10, frameW.Load(), frameH.Load(), framePxPerDp.Load())
		frees, took := a.Env.Fallback.Freed()
		var maxPause uint64
		for _, p := range ms.PauseNs {
			maxPause = max(maxPause, p)
		}
		fmt.Fprintf(out, "%s fonts=%q frees=%d free_us=%d gc_pause_total_us=%d gc_pause_max_us=%d fontfile_kB=%d\n",
			label, a.Env.Fallback.Loaded(), frees, took.Microseconds(), ms.PauseTotalNs/1000, maxPause/1000, r.fontfile)
		gpuKB, gpuTime, shmKB := buffers()
		fmt.Fprintf(out, "%s buffers dirty_kB=%d gpu_kB=%d shm_kB=%d cpu_ms=%d gpu_ms=%d %s\n",
			label, r.dirty, gpuKB, shmKB, cpuTime().Milliseconds(), gpuTime.Milliseconds(), frameStats())
		resetFrames()
		time.Sleep(pause)
		if prof != "" {
			runtime.GC() // after the numbers: makes the profile current
			f, err := os.OpenFile(filepath.Join(prof, label+".heap"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err == nil {
				_ = pprof.Lookup("heap").WriteTo(f, 0)
				f.Close()
			}
		}
	}

	if !waitFor(a, out, a.MemReady) {
		fail(out, "list did not load")
	}
	var count int
	onFrame(a, out, func() { count = a.MemCount() })
	time.Sleep(3 * time.Second)
	checkpoint("inbox")
	if os.Getenv("THUNDERGOPHER_MEMDRIVE_LIST") == "1" {
		var lines []string
		onFrame(a, out, func() { lines = a.MemList() })
		lines = append(lines, a.MemInboxes()...) // fetches, off the frame goroutine
		for _, l := range lines {
			fmt.Fprintln(out, l)
		}
		fmt.Fprintln(out, "listdone")
	}

	open := func(n int) {
		var ok bool
		onFrame(a, out, func() { ok = a.MemOpen(n) })
		if !ok {
			return
		}
		var bad bool
		if !waitFor(a, out, func() bool { done, f := a.MemOpened(); bad = f; return done }) || bad {
			failed++
		}
		if os.Getenv("THUNDERGOPHER_MEMDRIVE_HTML") == "view" {
			onFrame(a, out, a.MemViewHTML)
			if !waitFor(a, out, a.MemHTMLShown) {
				failed++
			}
		}
		opened++
		time.Sleep(300 * time.Millisecond)
		onFrame(a, out, func() { b, c := a.MemSize(); textBytes += b; chunks += c })
		for i := 1; i <= scroll; i++ {
			onFrame(a, out, func() { a.MemScroll(float32(i) / float32(scroll)) })
			time.Sleep(150 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if d, _ := time.ParseDuration(os.Getenv("THUNDERGOPHER_MEMDRIVE_SCROLLTEST")); d > 0 {
		run := func(label string, step func(px int)) {
			resetFrames()
			if prof != "" {
				if f, err := os.OpenFile(filepath.Join(prof, label+".cpu"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
					defer f.Close()
					_ = pprof.StartCPUProfile(f)
				}
			}
			onFrame(a, out, func() { frameStep = step })
			time.Sleep(d)
			onFrame(a, out, func() { frameStep = nil })
			pprof.StopCPUProfile()
			checkpoint(label)
		}
		run("scroll_list", a.MemScrollList)
		open(0)
		run("scroll_message", a.MemScrollBy)
		finish(win, out)
		return
	}
	for n := 0; n < min(5, count); n++ {
		open(n)
	}
	checkpoint("after5")
	time.Sleep(40 * time.Second)
	checkpoint("after5_idle40")
	for n := 5; n < min(20, count); n++ {
		open(n)
	}
	checkpoint("after20")
	onFrame(a, out, a.MemBack)
	time.Sleep(2 * time.Second)
	checkpoint("back")
	time.Sleep(40 * time.Second)
	checkpoint("back_idle40")
	finish(win, out)
}

func finish(win *app.Window, out io.Writer) {
	fmt.Fprintln(out, "done")
	if os.Getenv("THUNDERGOPHER_MEMDRIVE_EXIT") == "1" {
		win.Perform(system.ActionClose)
		time.Sleep(3 * time.Second)
		os.Exit(0)
	}
}

// dirty is the part of uss that is no file's page: the rest of uss changes with
// what other programs have the same libraries mapped.
type mem struct{ uss, dirty, pss, rss, goheap, fontfile int }

// smaps reads this process's memory totals. Only sizes are kept.
func smaps() (m mem) {
	kb := func(line string) int {
		f := strings.Fields(line)
		if len(f) < 2 {
			return 0
		}
		n, _ := strconv.Atoi(f[1])
		return n
	}
	roll, _ := os.ReadFile("/proc/self/smaps_rollup")
	for _, l := range strings.Split(string(roll), "\n") {
		switch {
		case strings.HasPrefix(l, "Rss:"):
			m.rss = kb(l)
		case strings.HasPrefix(l, "Pss:"):
			m.pss = kb(l)
		case strings.HasPrefix(l, "Private_Clean:"), strings.HasPrefix(l, "Private_Dirty:"):
			m.uss += kb(l)
			if strings.HasPrefix(l, "Private_Dirty:") {
				m.dirty = kb(l)
			}
		}
	}
	full, _ := os.ReadFile("/proc/self/smaps")
	s := bufio.NewScanner(bytes.NewReader(full))
	in, font := false, false
	for s.Scan() {
		l := s.Text()
		f := strings.Fields(l)
		if len(f) > 0 && !strings.HasSuffix(f[0], ":") { // mapping header
			in = strings.Contains(l, "[anon: Go: heap]")
			font = strings.Contains(l, "/fonts/")
		} else if in && strings.HasPrefix(l, "Rss:") {
			m.goheap += kb(l)
		} else if font && (strings.HasPrefix(l, "Private_Clean:") || strings.HasPrefix(l, "Private_Dirty:")) {
			m.fontfile += kb(l)
		}
	}
	return m
}
