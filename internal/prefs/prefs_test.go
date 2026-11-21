package prefs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	store, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load 返回错误: %v", err)
	}
	if got, want := store.Get(), Default(); got != want {
		t.Fatalf("默认偏好为 %+v，期望 %+v", got, want)
	}
	if got := store.Get().Theme; got != ThemeSystem {
		t.Fatalf("默认主题为 %q，期望 %q", got, ThemeSystem)
	}
}

func TestSetPersistsAcrossLoad(t *testing.T) {
	dir := t.TempDir()
	store, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetTheme(ThemeDark); err != nil {
		t.Fatalf("保存主题失败: %v", err)
	}
	if err := store.SetCloseToTray(true); err != nil {
		t.Fatalf("保存关闭到托盘失败: %v", err)
	}
	if err := store.SetNotifyDevice(false); err != nil {
		t.Fatalf("保存设备通知失败: %v", err)
	}

	reloaded, err := Load(dir)
	if err != nil {
		t.Fatalf("重新加载失败: %v", err)
	}
	if got, want := reloaded.Get(), (Prefs{Theme: ThemeDark, CloseToTray: true}); got != want {
		t.Fatalf("重新加载偏好为 %+v，期望 %+v", got, want)
	}

	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("偏好文件未写入: %v", err)
	}
}

func TestLoadInvalidThemeFallsBackToSystem(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"theme":"neon","closeToTray":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 返回错误: %v", err)
	}
	if got := store.Get().Theme; got != ThemeSystem {
		t.Fatalf("非法主题回退为 %q，期望 %q", got, ThemeSystem)
	}
	if !store.Get().CloseToTray {
		t.Fatal("已知字段应保留")
	}
	if !store.Get().NotifyDevice {
		t.Fatal("缺失字段应保留默认值")
	}
}

func TestLoadCorruptFileKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := Load(dir)
	if err == nil {
		t.Fatal("损坏的 JSON 应返回错误")
	}
	if got, want := store.Get(), Default(); got != want {
		t.Fatalf("损坏文件回退为 %+v，期望 %+v", got, want)
	}
}

func TestMemoryStoreDoesNotPersist(t *testing.T) {
	store, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetTheme(ThemeLight); err != nil {
		t.Fatalf("内存模式保存失败: %v", err)
	}
	if got := store.Get().Theme; got != ThemeLight {
		t.Fatalf("内存模式主题为 %q，期望 %q", got, ThemeLight)
	}
}

func TestOnChangeFiresOnlyOnChange(t *testing.T) {
	store, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var calls []Prefs
	store.OnChange(func(p Prefs) { calls = append(calls, p) })

	if err := store.SetTheme(ThemeSystem); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("值未变化时回调触发 %d 次", len(calls))
	}
	if err := store.SetTheme(ThemeDark); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].Theme != ThemeDark {
		t.Fatalf("回调记录为 %+v", calls)
	}
}
