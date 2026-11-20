package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"c-thermal-studio/internal/protocol"
)

const screenshotTimeout = 15 * time.Second

func (a *App) PressKey(key protocol.Key) {
	go a.pressKey(key)
}

func (a *App) pressKey(key protocol.Key) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.Dev.PressKey(ctx, key, 1); err != nil {
		a.Notify(NoticeError, keyErrorText(key, err))
	}
}

func keyErrorText(key protocol.Key, err error) string {
	name := map[protocol.Key]string{
		protocol.KeyLeft:  "左键",
		protocol.KeyRight: "右键",
		protocol.KeyEnter: "确认键",
		protocol.KeyPower: "电源/拍照键",
	}[key]
	if name == "" {
		name = fmt.Sprintf("按键 %d", key)
	}
	return name + " 操作失败: " + err.Error()
}

func (a *App) UpdateSettings(patch protocol.SettingsPatch, done string) {
	go func() {
		if err := a.Dev.UpdateSettings(patch); err != nil {
			a.Notify(NoticeError, "参数写入失败: "+err.Error())
			return
		}
		if done != "" {
			a.Notify(NoticeSuccess, done)
		}
	}()
}

func (a *App) SyncTime() {
	go func() {
		if err := a.Dev.SyncTime(); err != nil {
			a.Notify(NoticeError, "同步时间失败: "+err.Error())
			return
		}
		a.Notify(NoticeSuccess, "已同步电脑时间到设备 RTC")
	}()
}

func (a *App) RestoreDefaults() {
	go func() {
		if err := a.Dev.RestoreDefaults(); err != nil {
			a.Notify(NoticeError, "恢复出厂设置失败: "+err.Error())
			return
		}
		a.Notify(NoticeSuccess, "设备参数已恢复出厂设置")
	}()
}

func (a *App) RebootToBootloader() {
	go func() {
		if err := a.Dev.RebootToBootloader(); err != nil {
			a.Notify(NoticeError, "进入 Bootloader 失败: "+err.Error())
			return
		}
		a.Notify(NoticeInfo, "设备正在重启进入 UF2 Bootloader…")
	}()
}

func (a *App) DefaultScreenshotPath() string {
	name := "IMG_" + time.Now().Format("20060102_150405") + ".png"
	return filepath.Join(screenshotDir(), name)
}

func screenshotDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "."
	}
	return filepath.Join(home, "Pictures", "C-thermal")
}

func (a *App) SaveScreenshot(dest string) {
	go func() {
		img, err := a.capture(screenshotTimeout)
		if err != nil {
			a.Notify(NoticeError, "抓取设备画面失败: "+err.Error())
			return
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			a.Notify(NoticeError, "创建截图目录失败: "+err.Error())
			return
		}
		if err := writePNG(dest, img); err != nil {
			a.Notify(NoticeError, "保存截图失败: "+err.Error())
			return
		}
		a.Notify(NoticeSuccess, "截图已保存: "+dest)
	}()
}

func (a *App) CopyScreenshot() {
	go func() {
		img, err := a.capture(screenshotTimeout)
		if err != nil {
			a.Notify(NoticeError, "抓取设备画面失败: "+err.Error())
			return
		}
		data, err := encodePNG(img)
		if err != nil {
			a.Notify(NoticeError, "编码 PNG 失败: "+err.Error())
			return
		}
		if err := mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data)))); err != nil {
			a.Notify(NoticeError, "写入剪贴板失败: "+err.Error())
			return
		}
		a.Notify(NoticeSuccess, "设备画面已复制到剪贴板")
	}()
}

func (a *App) capture(timeout time.Duration) (*image.RGBA, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return a.Dev.GrabScreen(ctx)
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writePNG(path string, img image.Image) error {
	data, err := encodePNG(img)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func (a *App) SaveScreenshotWithDialog() {
	a.Notify(NoticeInfo, "正在抓取设备画面…")
	go func() {
		img, err := a.capture(screenshotTimeout)
		if err != nil {
			a.Notify(NoticeError, "抓取设备画面失败: "+err.Error())
			return
		}
		data, err := encodePNG(img)
		if err != nil {
			a.Notify(NoticeError, "编码 PNG 失败: "+err.Error())
			return
		}
		mygo.RunOnMain(func() {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent:      a.Window(),
				Title:       "保存设备画面",
				DefaultPath: a.DefaultScreenshotPath(),
				Filters:     []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
			})
			if err != nil || path == "" {
				return
			}
			go func() {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					a.Notify(NoticeError, "创建目录失败: "+err.Error())
					return
				}
				if err := os.WriteFile(path, data, 0o644); err != nil {
					a.Notify(NoticeError, "保存截图失败: "+err.Error())
					return
				}
				a.Notify(NoticeSuccess, "截图已保存: "+path)
			}()
		})
	}()
}
