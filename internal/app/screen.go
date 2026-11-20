package app

import (
	"context"
	"image"
	"sync"
	"time"
)

const (
	defaultScreenInterval = 900 * time.Millisecond
	minScreenInterval     = 400 * time.Millisecond
)

type ScreenInfo struct {
	Wanted   bool
	Interval time.Duration
	Seq      uint64
	At       time.Time
	Error    string
	Duration time.Duration
}

type Screen struct {
	mu       sync.Mutex
	wanted   bool
	interval time.Duration
	last     *image.RGBA
	seq      uint64
	at       time.Time
	err      string
	duration time.Duration
	kick     bool
	once     bool

	grab    func(context.Context) (*image.RGBA, error)
	onFrame func(*image.RGBA)
	changed func()

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewScreen() *Screen {
	return &Screen{}
}

func (s *Screen) Start(grab func(context.Context) (*image.RGBA, error), onFrame func(*image.RGBA), changed func()) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	s.grab = grab
	s.onFrame = onFrame
	s.changed = changed
	if s.interval <= 0 {
		s.interval = defaultScreenInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.loop(ctx)
	}()
}

func (s *Screen) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

func (s *Screen) SetWanted(wanted bool) {
	s.mu.Lock()
	s.wanted = wanted
	s.mu.Unlock()
}

func (s *Screen) SetInterval(d time.Duration) {
	if d < minScreenInterval {
		d = minScreenInterval
	}
	s.mu.Lock()
	s.interval = d
	s.mu.Unlock()
}

func (s *Screen) Kick() {
	s.mu.Lock()
	s.kick = true
	s.mu.Unlock()
}

func (s *Screen) GrabOnce() {
	s.mu.Lock()
	s.kick = true
	s.once = true
	s.mu.Unlock()
}

func (s *Screen) Info() ScreenInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ScreenInfo{
		Wanted:   s.wanted,
		Interval: s.interval,
		Seq:      s.seq,
		At:       s.at,
		Error:    s.err,
		Duration: s.duration,
	}
}

func (s *Screen) Last() (*image.RGBA, uint64, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.seq, s.at
}

func (s *Screen) loop(ctx context.Context) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		s.mu.Lock()
		wanted := s.wanted
		interval := s.interval
		kick := s.kick
		once := s.once
		attemptAt := s.at
		grab := s.grab
		s.kick = false
		s.once = false
		s.mu.Unlock()

		if (!wanted && !once) || grab == nil {
			continue
		}
		if !kick && !s.at.IsZero() && time.Since(attemptAt) < interval {
			continue
		}

		start := time.Now()
		ctxGrab, cancel := context.WithTimeout(ctx, 8*time.Second)
		img, err := grab(ctxGrab)
		cancel()
		elapsed := time.Since(start)

		s.mu.Lock()
		s.at = time.Now()
		s.duration = elapsed
		if err != nil {
			s.err = err.Error()
		} else {
			s.last = img
			s.seq++
			s.err = ""
		}
		s.mu.Unlock()

		if err == nil {
			if s.onFrame != nil {
				s.onFrame(img)
			}
			continue
		}
		if s.changed != nil {
			s.changed()
		}
		s.mu.Lock()
		interval = s.interval
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
