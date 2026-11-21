// Package prefs 负责应用级偏好的加载、校验与 JSON 持久化。
package prefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const FileName = "prefs.json"

type Theme string

const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

type Prefs struct {
	Theme        Theme `json:"theme"`
	CloseToTray  bool  `json:"closeToTray"`
	NotifyDevice bool  `json:"notifyDevice"`
}

func Default() Prefs {
	return Prefs{Theme: ThemeSystem, NotifyDevice: true}
}

func (t Theme) Normalized() Theme {
	switch t {
	case ThemeLight, ThemeDark:
		return t
	default:
		return ThemeSystem
	}
}

func (p Prefs) normalized() Prefs {
	p.Theme = p.Theme.Normalized()
	return p
}

type Store struct {
	mu        sync.RWMutex
	path      string
	p         Prefs
	listeners []func(Prefs)
}

// Load 读取 dir/prefs.json；文件不存在时返回默认值，损坏时返回默认值与错误。
func Load(dir string) (*Store, error) {
	s := &Store{p: Default()}
	if dir == "" {
		return s, nil
	}
	s.path = filepath.Join(dir, FileName)
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	p := Default()
	if err := json.Unmarshal(data, &p); err != nil {
		return s, fmt.Errorf("解析 %s: %w", s.path, err)
	}
	s.p = p.normalized()
	return s, nil
}

func (s *Store) Get() Prefs {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.p
}

// OnChange 注册偏好变化回调，回调在 Set 返回前执行。
func (s *Store) OnChange(fn func(Prefs)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

func (s *Store) Set(p Prefs) error {
	p = p.normalized()
	s.mu.Lock()
	if p == s.p {
		s.mu.Unlock()
		return nil
	}
	s.p = p
	listeners := append([]func(Prefs){}, s.listeners...)
	path := s.path
	s.mu.Unlock()

	var err error
	if path != "" {
		err = write(path, p)
	}
	for _, fn := range listeners {
		fn(p)
	}
	return err
}

func (s *Store) SetTheme(theme Theme) error {
	p := s.Get()
	p.Theme = theme
	return s.Set(p)
}

func (s *Store) SetCloseToTray(v bool) error {
	p := s.Get()
	p.CloseToTray = v
	return s.Set(p)
}

func (s *Store) SetNotifyDevice(v bool) error {
	p := s.Get()
	p.NotifyDevice = v
	return s.Set(p)
}

func write(path string, p Prefs) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".prefs-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
