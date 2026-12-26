//go:build wechat

package onix

import (
	"runtime"
	"syscall/js"
	"time"

	"github.com/onix-engine/onix/internal/framestats"
)

const wechatFrameLoop = true

var frameStats struct {
	start, last           time.Time
	logic, render, upload time.Duration
	bins                  [251]int
	count, slow, stalled  int
	gc                    uint32
}

func beginFrameStats() time.Time {
	if framestats.Enabled {
		return time.Now()
	}
	return time.Time{}
}

func endFrameStats(start, render time.Time) {
	if !framestats.Enabled {
		return
	}
	s := &frameStats
	now := time.Now()
	upload := time.Duration(framestats.Upload.Swap(0))
	if !s.last.IsZero() {
		dt := now.Sub(s.last)
		s.bins[min(250, max(0, dt.Round(time.Millisecond).Milliseconds()))]++
		s.count++
		if dt > 33*time.Millisecond {
			s.slow++
		}
		if dt > 50*time.Millisecond {
			s.stalled++
		}
		s.logic = max(s.logic, render.Sub(start))
		s.render = max(s.render, now.Sub(render))
		s.upload = max(s.upload, upload)
	}
	s.last = now
	elapsed := now.Sub(s.start)
	if elapsed < 5*time.Second {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if s.count > 0 {
		percentile := func(p int) int {
			total := 0
			for ms, n := range s.bins {
				total += n
				if total*100 >= s.count*p {
					return ms
				}
			}
			return 250
		}
		fps := float64(s.count) / elapsed.Seconds()
		js.Global().Get("console").Call("log", "[Onix] frames fps", float64(int(fps*10+0.5))/10,
			"p95/p99 ms", percentile(95), percentile(99), ">33/>50", s.slow, s.stalled,
			"max update/render/audioUpload ms", s.logic.Milliseconds(), s.render.Milliseconds(), s.upload.Milliseconds(),
			"GC", m.NumGC-s.gc, "heap MiB", float64(m.HeapAlloc*10>>20)/10)
	}
	s.start, s.gc = now, m.NumGC
	clear(s.bins[:])
	s.count, s.slow, s.stalled = 0, 0, 0
	s.logic, s.render, s.upload = 0, 0, 0
}
