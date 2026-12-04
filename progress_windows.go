package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

type transferMeter struct {
	mu                     sync.Mutex
	total, done, lastBytes int64
	last                   time.Time
	live                   bool
	speed                  float64
}

func newTransferMeter(offset, total int64) *transferMeter {
	var mode uint32
	p := &transferMeter{total: total, done: offset, lastBytes: offset, last: time.Now(), live: syscall.GetConsoleMode(syscall.Handle(os.Stderr.Fd()), &mode) == nil}
	if p.live {
		p.draw()
	}
	return p
}
func (p *transferMeter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done += int64(len(b))
	elapsed := time.Since(p.last)
	interval := 500 * time.Millisecond
	if !p.live {
		interval = 15 * time.Second
	}
	if elapsed >= interval {
		p.sample()
		p.draw()
		if !p.live {
			fmt.Fprintln(os.Stderr)
		}
	}
	return len(b), nil
}
func (p *transferMeter) creditCached(n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done += n
	p.lastBytes += n
	if p.live && n > 0 {
		p.draw()
	}
}

func (p *transferMeter) sample() {
	now := time.Now()
	if p.done > p.lastBytes {
		p.speed = float64(p.done-p.lastBytes) / now.Sub(p.last).Seconds() / (1 << 20)
	}
	p.last, p.lastBytes = now, p.done
}
func (p *transferMeter) draw() {
	fraction := 0.0
	if p.total > 0 {
		fraction = min(1, float64(p.done)/float64(p.total))
	}
	if p.live {
		cells := int(fraction * 12)
		fmt.Fprintf(os.Stderr, "\r[%s%s] ", strings.Repeat("=", cells), strings.Repeat("-", 12-cells))
	}
	fmt.Fprintf(os.Stderr, "%5.1f%%  %.1f/%.1f MiB  %.2f MiB/s  ", fraction*100, float64(p.done)/(1<<20), float64(p.total)/(1<<20), p.speed)
}
func (p *transferMeter) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sample()
	p.draw()
	fmt.Fprintln(os.Stderr)
}
