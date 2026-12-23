//go:build memdrive

package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

// Frame times, processor time and the pixel buffers that USS leaves out.

// frameLog has the duration of every frame since the last reset. A frame
// starts when the app gets the event and ends when e.Frame returns, which is
// after the pixels were handed to the compositor. With the GPU, drawing then
// goes on in the background; see gpuTime.
var frameLog struct {
	sync.Mutex
	start, laid time.Time
	total, draw []time.Duration
}

func frameStart() {
	frameLog.Lock()
	frameLog.start = time.Now()
	frameLog.Unlock()
}

// memFrameLaid marks the end of the layout, before rendering. While the driver
// scrolls it also asks for the next frame.
func memFrameLaid(gtx layout.Context) {
	if frameStep != nil {
		gtx.Execute(op.InvalidateCmd{})
	}
	frameLog.Lock()
	frameLog.laid = time.Now()
	frameLog.Unlock()
}

func memFrameDone() {
	now := time.Now()
	frameLog.Lock()
	defer frameLog.Unlock()
	if len(frameLog.total) < 1<<16 {
		frameLog.total = append(frameLog.total, now.Sub(frameLog.start))
		frameLog.draw = append(frameLog.draw, now.Sub(frameLog.laid))
	}
}

func resetFrames() {
	frameLog.Lock()
	frameLog.total, frameLog.draw = frameLog.total[:0], frameLog.draw[:0]
	frameLog.Unlock()
}

// frameStats reports the median and 95th percentile since the last reset.
func frameStats() string {
	frameLog.Lock()
	defer frameLog.Unlock()
	pct := func(d []time.Duration, p int) int64 {
		if len(d) == 0 {
			return 0
		}
		s := slices.Sorted(slices.Values(d))
		return s[min(len(s)-1, len(s)*p/100)].Microseconds()
	}
	t, d := frameLog.total, frameLog.draw
	return fmt.Sprintf("frames=%d frame_med_us=%d frame_p95_us=%d draw_med_us=%d draw_p95_us=%d", len(t), pct(t, 50), pct(t, 95), pct(d, 50), pct(d, 95))
}

// cpuTime is the processor time of the process so far.
func cpuTime() time.Duration {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// buffers reads what USS leaves out: the memory the GPU driver holds for this
// process, the time its engines worked for it, and the full size of the wl_shm
// buffers.
func buffers() (gpuKB int, gpuTime time.Duration, shmKB int) {
	seen := map[string]bool{}
	fds, _ := os.ReadDir("/proc/self/fdinfo")
	for _, fd := range fds {
		b, err := os.ReadFile("/proc/self/fdinfo/" + fd.Name())
		if err != nil || !strings.Contains(string(b), "drm-client-id:") {
			continue
		}
		var id string
		var kb int
		var ns int64
		for l := range strings.Lines(string(b)) {
			k, v, _ := strings.Cut(l, ":")
			f := strings.Fields(v)
			if len(f) == 0 {
				continue
			}
			n, _ := strconv.ParseInt(f[0], 10, 64)
			switch {
			case k == "drm-client-id" || k == "drm-pdev":
				id += f[0] + " "
			case strings.HasPrefix(k, "drm-resident-"):
				if len(f) > 1 && f[1] == "MiB" {
					n <<= 10
				} else if len(f) == 1 {
					n >>= 10
				}
				kb += int(n)
			case strings.HasPrefix(k, "drm-engine-") && len(f) > 1 && f[1] == "ns":
				ns += n
			}
		}
		// Several descriptors can belong to one client.
		if !seen[id] {
			seen[id] = true
			gpuKB += kb
			gpuTime += time.Duration(ns)
		}
	}
	maps, _ := os.ReadFile("/proc/self/maps")
	for l := range strings.Lines(string(maps)) {
		if strings.Contains(l, "/memfd:gio-frame") {
			var a, b uint64
			if n, _ := fmt.Sscanf(l, "%x-%x", &a, &b); n == 2 {
				shmKB += int((b - a) >> 10)
			}
		}
	}
	return gpuKB, gpuTime, shmKB
}
