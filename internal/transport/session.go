package transport

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type sessionKeeper struct {
	send     func(op uint16) error
	interval time.Duration

	mu       sync.Mutex
	cancel   context.CancelFunc
	done     chan struct{}
	attached bool
}

func newSessionKeeper(interval time.Duration, send func(op uint16) error) *sessionKeeper {
	if interval <= 0 {
		interval = SessionHeartbeatInterval
	}
	return &sessionKeeper{send: send, interval: interval}
}

func (s *sessionKeeper) start(parent context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return
	}

	if err := s.send(SessionOpAttach); err != nil {
		slog.Warn("会话 ATTACH 失败，设备状态栏 USB 图标可能不会点亮", "错误", err)
	}

	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done
	s.attached = true
	go s.loop(ctx, done)
}

func (s *sessionKeeper) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.send(SessionOpKeepalive); err != nil {
				slog.Debug("会话心跳发送失败", "错误", err)
			}
		}
	}
}

func (s *sessionKeeper) stop() error {
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	attached := s.attached
	s.cancel = nil
	s.done = nil
	s.attached = false
	s.mu.Unlock()

	if cancel == nil {
		return nil
	}

	cancel()
	<-done
	if !attached {
		return nil
	}
	return s.send(SessionOpDetach)
}
