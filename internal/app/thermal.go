package app

import (
	"context"
	"sync"
	"time"

	"c-thermal-studio/internal/protocol"
)

const (
	defaultThermalInterval = 500 * time.Millisecond
	minThermalInterval     = 100 * time.Millisecond
)

type ThermalInfo struct {
	Wanted   bool
	Interval time.Duration
	Seq      uint64
	At       time.Time
	Error    string
	Duration time.Duration
}

type Thermal struct {
	mu       sync.Mutex
	wanted   bool
	interval time.Duration
	last     *protocol.ThermalFrame
	seq      uint64
	at       time.Time
	err      string
	duration time.Duration
	kick     bool
	once     bool

	grab    func(context.Context) (*protocol.ThermalFrame, error)
	onFrame func(*protocol.ThermalFrame)
	changed func()

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewThermal() *Thermal {
	return &Thermal{}
}

func (t *Thermal) Start(grab func(context.Context) (*protocol.ThermalFrame, error), onFrame func(*protocol.ThermalFrame), changed func()) {
	t.mu.Lock()
	if t.cancel != nil {
		t.mu.Unlock()
		return
	}
	t.grab = grab
	t.onFrame = onFrame
	t.changed = changed
	if t.interval <= 0 {
		t.interval = defaultThermalInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.mu.Unlock()

	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		t.loop(ctx)
	}()
}

func (t *Thermal) Stop() {
	t.mu.Lock()
	cancel := t.cancel
	t.cancel = nil
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	t.wg.Wait()
}

func (t *Thermal) SetWanted(wanted bool) {
	t.mu.Lock()
	t.wanted = wanted
	t.mu.Unlock()
}

func (t *Thermal) SetInterval(d time.Duration) {
	if d < minThermalInterval {
		d = minThermalInterval
	}
	t.mu.Lock()
	t.interval = d
	t.mu.Unlock()
}

func (t *Thermal) GrabOnce() {
	t.mu.Lock()
	t.kick = true
	t.once = true
	t.mu.Unlock()
}

func (t *Thermal) Info() ThermalInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	return ThermalInfo{
		Wanted:   t.wanted,
		Interval: t.interval,
		Seq:      t.seq,
		At:       t.at,
		Error:    t.err,
		Duration: t.duration,
	}
}

func (t *Thermal) Last() (*protocol.ThermalFrame, uint64, time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last, t.seq, t.at
}

func (t *Thermal) loop(ctx context.Context) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		t.mu.Lock()
		wanted := t.wanted
		interval := t.interval
		kick := t.kick
		once := t.once
		attemptAt := t.at
		grab := t.grab
		t.kick = false
		t.once = false
		t.mu.Unlock()

		if (!wanted && !once) || grab == nil {
			continue
		}
		if !kick && !attemptAt.IsZero() && time.Since(attemptAt) < interval {
			continue
		}

		start := time.Now()
		ctxGrab, cancel := context.WithTimeout(ctx, 5*time.Second)
		frame, err := grab(ctxGrab)
		cancel()
		elapsed := time.Since(start)

		t.mu.Lock()
		t.at = time.Now()
		t.duration = elapsed
		if err != nil {
			t.err = err.Error()
		} else {
			t.last = frame
			t.seq++
			t.err = ""
		}
		t.mu.Unlock()

		if err == nil {
			if t.onFrame != nil {
				t.onFrame(frame)
			}
			continue
		}
		if t.changed != nil {
			t.changed()
		}
		t.mu.Lock()
		interval = t.interval
		t.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
