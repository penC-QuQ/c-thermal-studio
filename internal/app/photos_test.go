package app

import (
	"os"
	"path/filepath"
	"testing"

	"c-thermal-studio/internal/gallery"
)

func TestFindNewPhoto(t *testing.T) {
	root := t.TempDir()
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte("bmp"), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}

	write("IMG_0001.bmp")
	seen := map[string]struct{}{"IMG_0001.bmp": {}}
	if item, found, err := findNewPhoto(root, seen); err != nil || item.Name != "" || found != root {
		t.Fatalf("不应把已有照片当作新照片: %+v found=%q err=%v", item, found, err)
	}

	write("notes.txt")
	if item, _, err := findNewPhoto(root, seen); err != nil || item.Name != "" {
		t.Fatalf("不应把非 IMG 文件当作照片: %+v err=%v", item, err)
	}

	write("IMG_0002.bmp")
	item, found, err := findNewPhoto(root, seen)
	if err != nil || item.Name != "IMG_0002.bmp" {
		t.Fatalf("未发现新照片: %+v err=%v", item, err)
	}
	if found != root {
		t.Fatalf("发现根目录 = %q，期望 %q", found, root)
	}
	if item.Path != filepath.Join(root, "IMG_0002.bmp") {
		t.Fatalf("照片路径 = %q", item.Path)
	}
}

func TestPhotoMatchesTrigger(t *testing.T) {
	photo := &gallery.PhotoThermal{Seq: 100}
	if !photoMatchesTrigger(photo, 120, false) {
		t.Fatal("无触发序号时应接受照片")
	}
	if photoMatchesTrigger(photo, 120, true) {
		t.Fatal("早于触发序号的旧照片不应被接受")
	}
	if !photoMatchesTrigger(photo, 100, true) {
		t.Fatal("与触发序号相同的照片应被接受")
	}
}
