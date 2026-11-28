package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"c-thermal-studio/internal/gallery"
	"c-thermal-studio/internal/protocol"
)

const (
	photoSaveTimeout  = 8 * time.Second
	photoPollInterval = 250 * time.Millisecond
)

type photoBaseline struct {
	root  string
	names map[string]struct{}
	ready bool
}

// TakePhoto 触发设备拍照并等待 SD 卡写入完成。
func (a *App) TakePhoto() {
	if !a.photoMu.TryLock() {
		a.Notify(NoticeWarning, "上一张照片仍在保存，请稍候")
		return
	}
	go func() {
		defer a.photoMu.Unlock()
		a.takePhoto()
	}()
}

func (a *App) takePhoto() {
	a.Notify(NoticeInfo, "正在拍照，等待设备写入 SD 卡…")

	baseline := snapshotPhotos()
	if baseline.root != "" && !baseline.ready {
		a.Notify(NoticeWarning, "无法读取 SD 卡目录，拍照已取消，请稍后重试")
		return
	}

	triggerSeq, hasSeq := a.currentThermalSeq()
	if err := a.pressPower(); err != nil {
		a.Notify(NoticeError, keyErrorText(protocol.KeyPower, err))
		return
	}

	seen := make(map[string]struct{}, len(baseline.names)+1)
	for name := range baseline.names {
		seen[name] = struct{}{}
	}

	deadline := time.Now().Add(photoSaveTimeout)
	var pending gallery.Item
	var scanErr error
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		if remaining > photoPollInterval {
			remaining = photoPollInterval
		}
		time.Sleep(remaining)

		item, foundRoot, err := findNewPhoto(baseline.root, seen)
		if foundRoot != "" {
			baseline.root = foundRoot
		}
		if err != nil {
			scanErr = err
			continue
		}
		scanErr = nil
		if item.Name == "" {
			continue
		}
		photo, err := gallery.LoadThermalPhoto(item.Path)
		if err != nil {
			pending = item
			continue
		}
		if !photoMatchesTrigger(photo, triggerSeq, hasSeq) {
			seen[item.Name] = struct{}{}
			if pending.Name == item.Name {
				pending = gallery.Item{}
			}
			continue
		}
		a.bumpGallery()
		a.Notify(NoticeSuccess, "照片已保存: "+item.Name)
		return
	}

	if pending.Name != "" {
		if _, err := gallery.LoadImage(pending.Path); err == nil {
			a.bumpGallery()
		}
		a.Notify(NoticeWarning, "检测到新照片 "+pending.Name+"，但温度数据尚未写完或固件不支持照片温度尾部")
		return
	}
	if scanErr != nil {
		a.Notify(NoticeWarning, "等待拍照保存时读取 SD 卡失败: "+scanErr.Error())
		return
	}
	a.Notify(NoticeWarning, "未检测到新照片：请确认设备处于热成像页、SD 卡可用，且上一张照片已保存完成")
}

func (a *App) pressPower() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return a.Dev.PressKey(ctx, protocol.KeyPower, 1)
}

func (a *App) currentThermalSeq() (uint32, bool) {
	if frame, _, at := a.Thm.Last(); frame != nil && time.Since(at) < 2*time.Second {
		return frame.Seq, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	frame, err := a.Dev.GrabThermal(ctx)
	if err != nil || frame == nil {
		return 0, false
	}
	return frame.Seq, true
}

func snapshotPhotos() photoBaseline {
	baseline := photoBaseline{names: map[string]struct{}{}}
	root, err := gallery.FindDeviceRoot()
	if err != nil {
		return baseline
	}
	baseline.root = root
	entries, err := os.ReadDir(root)
	if err != nil {
		return baseline
	}
	for _, entry := range entries {
		if isPhotoEntry(entry) {
			baseline.names[entry.Name()] = struct{}{}
		}
	}
	baseline.ready = true
	return baseline
}

func findNewPhoto(root string, seen map[string]struct{}) (gallery.Item, string, error) {
	if root == "" {
		found, err := gallery.FindDeviceRoot()
		if err != nil {
			return gallery.Item{}, "", err
		}
		root = found
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return gallery.Item{}, root, err
	}
	for _, entry := range entries {
		if !isPhotoEntry(entry) {
			continue
		}
		name := entry.Name()
		if _, ok := seen[name]; ok {
			continue
		}
		return gallery.Item{Name: name, Path: filepath.Join(root, name)}, root, nil
	}
	return gallery.Item{}, root, nil
}

func photoMatchesTrigger(photo *gallery.PhotoThermal, triggerSeq uint32, hasSeq bool) bool {
	if !hasSeq {
		return true
	}
	return photo.Seq >= triggerSeq
}

func isPhotoEntry(entry os.DirEntry) bool {
	if entry.IsDir() {
		return false
	}
	name := entry.Name()
	return strings.HasPrefix(strings.ToUpper(name), "IMG_") &&
		strings.EqualFold(filepath.Ext(name), ".bmp")
}
