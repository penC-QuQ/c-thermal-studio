package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"sync"
	"time"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/transport"
	"c-thermal-studio/internal/uf2"
)

type ConnState int

const (
	StateDisconnected ConnState = iota
	StateConnecting
	StateOnline
	StateBootloader
)

func (s ConnState) String() string {
	switch s {
	case StateConnecting:
		return "连接中"
	case StateOnline:
		return "App 在线"
	case StateBootloader:
		return "Bootloader"
	default:
		return "未连接"
	}
}

var ErrOffline = errors.New("设备未连接")

const (
	reconnectDelay = 1500 * time.Millisecond
	pingInterval   = 2 * time.Second
)

type Status struct {
	State    ConnState
	Version  string
	Width    int
	Height   int
	Volume   string
	Error    string
	Since    time.Time
	LastSeen time.Time
}

type Device struct {
	mu      sync.RWMutex
	st      Status
	client  *protocol.Client
	changed func()
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	settingsMu     sync.RWMutex
	settings       protocol.Settings
	settingsLoaded bool
	settingsAt     time.Time
	settingsSeq    uint64
	settingsErr    string
}

func NewDevice() *Device {
	return &Device{st: Status{State: StateDisconnected}}
}

func (d *Device) Start(changed func()) {
	d.mu.Lock()
	if d.cancel != nil {
		d.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	d.changed = changed
	d.mu.Unlock()

	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.loop(ctx)
	}()
}

func (d *Device) Stop() {
	d.mu.Lock()
	cancel := d.cancel
	d.cancel = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.wg.Wait()
	d.closeClient()
}

func (d *Device) Status() Status {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.st
}

func (d *Device) Online() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.st.State == StateOnline && d.client != nil
}

func (d *Device) loop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if d.tryConnect(ctx) {
			d.watch(ctx)
			continue
		}
		if !sleepCtx(ctx, reconnectDelay) {
			return
		}
	}
}

func (d *Device) tryConnect(ctx context.Context) bool {
	d.setState(Status{State: StateConnecting, Since: time.Now()})

	if vol, err := uf2.FindVolumeByLabel(uf2.DefaultVolumeLabel); err == nil {
		d.setState(Status{State: StateBootloader, Volume: vol, Since: time.Now()})
		return true
	}

	client := protocol.NewClient(transport.NewWinUSB(transport.Options{}))
	if err := client.Open(); err != nil {
		_ = client.Close()
		slog.Debug("打开设备失败", "错误", err)
		d.setDisconnected(err.Error())
		return false
	}
	_ = client.Flush()

	info, err := client.Ping()
	if err != nil {
		_ = client.Close()
		slog.Debug("PING 失败", "错误", err)
		d.setDisconnected(err.Error())
		return false
	}

	d.mu.Lock()
	d.client = client
	d.st = Status{
		State:    StateOnline,
		Version:  info.Version(),
		Width:    int(info.Width),
		Height:   int(info.Height),
		Since:    time.Now(),
		LastSeen: time.Now(),
	}
	d.mu.Unlock()
	slog.Info("设备已连接", "固件", info.Version(), "分辨率", fmt.Sprintf("%dx%d", info.Width, info.Height))
	d.notify()
	d.refreshSettings(ctx)
	return true
}

func (d *Device) watch(ctx context.Context) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		switch d.Status().State {
		case StateBootloader:
			if _, err := uf2.FindVolumeByLabel(uf2.DefaultVolumeLabel); err != nil {
				d.setDisconnected("")
				return
			}
		case StateOnline:
			if err := d.pingOnce(); err != nil {
				slog.Warn("设备心跳失败，判定离线", "错误", err)
				d.setDisconnected(err.Error())
				return
			}
		default:
			return
		}
	}
}

func (d *Device) pingOnce() error {
	client := d.Client()
	if client == nil {
		return ErrOffline
	}
	info, err := client.Ping()
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.st.Version = info.Version()
	d.st.Width = int(info.Width)
	d.st.Height = int(info.Height)
	d.st.LastSeen = time.Now()
	d.st.Error = ""
	d.mu.Unlock()
	return nil
}

func (d *Device) Client() *protocol.Client {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.st.State != StateOnline {
		return nil
	}
	return d.client
}

func (d *Device) closeClient() {
	d.mu.Lock()
	client := d.client
	d.client = nil
	d.mu.Unlock()
	if client != nil {
		if err := client.Close(); err != nil {
			slog.Debug("关闭设备失败", "错误", err)
		}
	}
}

func (d *Device) setDisconnected(reason string) {
	d.closeClient()
	d.mu.Lock()
	d.st = Status{State: StateDisconnected, Error: reason, Since: time.Now()}
	d.mu.Unlock()
	d.settingsMu.Lock()
	d.settingsLoaded = false
	d.settingsSeq++
	d.settingsMu.Unlock()
	d.notify()
}

func (d *Device) setState(st Status) {
	d.mu.Lock()
	d.st = st
	d.mu.Unlock()
	d.notify()
}

func (d *Device) notify() {
	d.mu.RLock()
	changed := d.changed
	d.mu.RUnlock()
	if changed != nil {
		changed()
	}
}

func (d *Device) Reconnect() {
	d.closeClient()
	d.mu.Lock()
	was := d.st.State
	d.st = Status{State: StateDisconnected, Since: time.Now()}
	d.mu.Unlock()
	if was != StateDisconnected {
		d.notify()
	}
}

func (d *Device) GrabScreen(ctx context.Context) (*image.RGBA, error) {
	client := d.Client()
	if client == nil {
		return nil, ErrOffline
	}
	img, err := client.GetScreenImage(ctx)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.st.LastSeen = time.Now()
	d.mu.Unlock()
	return img, nil
}

func (d *Device) GrabThermal(ctx context.Context) (*protocol.ThermalFrame, error) {
	client := d.Client()
	if client == nil {
		return nil, ErrOffline
	}
	frame, err := client.GetThermalFrame(ctx)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.st.LastSeen = time.Now()
	d.mu.Unlock()
	return frame, nil
}

func (d *Device) PressKey(ctx context.Context, key protocol.Key, count int) error {
	client := d.Client()
	if client == nil {
		return ErrOffline
	}
	return client.PressKey(ctx, key, count, 60, 90*time.Millisecond)
}

func (d *Device) RebootToBootloader() error {
	client := d.Client()
	if client == nil {
		return ErrOffline
	}
	if err := client.RebootToBootloader(); err != nil {
		return err
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		d.closeClientWithState()
	}()
	return nil
}

// PrepareFlash 停止设备管理循环、释放 WinUSB 句柄并等待 C-THERMAL 升级盘挂载。
func (d *Device) PrepareFlash(ctx context.Context) error {
	d.mu.Lock()
	cancel := d.cancel
	d.cancel = nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.wg.Wait()

	client := d.Client()
	if client != nil {
		if err := client.RebootToBootloader(); err != nil {
			d.closeClient()
			d.setDisconnected(err.Error())
			return fmt.Errorf("发送进入 Bootloader 命令失败: %w", err)
		}
	}
	d.closeClient()
	d.mu.Lock()
	d.st = Status{State: StateDisconnected, Since: time.Now()}
	d.mu.Unlock()
	d.notify()

	root, err := uf2.WaitForVolume(ctx, uf2.DefaultVolumeLabel, 20*time.Second)
	if err != nil {
		return fmt.Errorf("等待 C-THERMAL 升级盘失败: %w", err)
	}
	d.setState(Status{State: StateBootloader, Volume: root, Since: time.Now()})
	return nil
}

// Resume 重新启动设备管理循环。
func (d *Device) Resume() {
	d.mu.RLock()
	running := d.cancel != nil
	changed := d.changed
	d.mu.RUnlock()
	if running {
		return
	}
	d.Start(changed)
}

func (d *Device) closeClientWithState() {
	d.setDisconnected("")
}

type SettingsSnapshot struct {
	Settings protocol.Settings
	Loaded   bool
	At       time.Time
	Seq      uint64
	Err      string
}

func (d *Device) SettingsSnapshot() SettingsSnapshot {
	d.settingsMu.RLock()
	defer d.settingsMu.RUnlock()
	return SettingsSnapshot{
		Settings: d.settings,
		Loaded:   d.settingsLoaded,
		At:       d.settingsAt,
		Seq:      d.settingsSeq,
		Err:      d.settingsErr,
	}
}

func (d *Device) refreshSettings(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	client := d.Client()
	if client == nil {
		return
	}
	settings, err := client.GetSettings()

	d.settingsMu.Lock()
	if err != nil {
		d.settingsErr = err.Error()
	} else {
		d.settings = settings
		d.settingsLoaded = true
		d.settingsAt = time.Now()
		d.settingsErr = ""
	}
	d.settingsSeq++
	d.settingsMu.Unlock()
	d.notify()
}

func (d *Device) RefreshSettings() {
	go d.refreshSettings(context.Background())
}

func (d *Device) UpdateSettings(patch protocol.SettingsPatch) error {
	client := d.Client()
	if client == nil {
		return ErrOffline
	}
	if err := client.UpdateSettings(patch); err != nil {
		return err
	}
	d.refreshSettings(context.Background())
	return nil
}

func (d *Device) SyncTime() error {
	client := d.Client()
	if client == nil {
		return ErrOffline
	}
	now := true
	if err := client.UpdateSettings(protocol.SettingsPatch{SyncTime: &now}); err != nil {
		return err
	}
	d.refreshSettings(context.Background())
	return nil
}

func (d *Device) RestoreDefaults() error {
	client := d.Client()
	if client == nil {
		return ErrOffline
	}
	reset := true
	if err := client.UpdateSettings(protocol.SettingsPatch{Reset: &reset}); err != nil {
		return err
	}
	d.refreshSettings(context.Background())
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
