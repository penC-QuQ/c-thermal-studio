package uf2

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type uf2Header struct {
	magic0      uint32
	magic1      uint32
	flags       uint32
	address     uint32
	payloadSize uint32
	blockNo     uint32
	numBlocks   uint32
	familyID    uint32
	magicEnd    uint32
}

func imageWith(sp, reset uint32, size int) []byte {
	if size < 8 {
		size = 8
	}
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*7 + 3)
	}
	binary.LittleEndian.PutUint32(data[0:4], sp)
	binary.LittleEndian.PutUint32(data[4:8], reset)
	return data
}

func decodeHeader(t *testing.T, block []byte) uf2Header {
	t.Helper()
	if len(block) != BlockSize {
		t.Fatalf("块长度应为 %d，实际 %d", BlockSize, len(block))
	}
	return uf2Header{
		magic0:      binary.LittleEndian.Uint32(block[0:4]),
		magic1:      binary.LittleEndian.Uint32(block[4:8]),
		flags:       binary.LittleEndian.Uint32(block[8:12]),
		address:     binary.LittleEndian.Uint32(block[12:16]),
		payloadSize: binary.LittleEndian.Uint32(block[16:20]),
		blockNo:     binary.LittleEndian.Uint32(block[20:24]),
		numBlocks:   binary.LittleEndian.Uint32(block[24:28]),
		familyID:    binary.LittleEndian.Uint32(block[28:32]),
		magicEnd:    binary.LittleEndian.Uint32(block[508:512]),
	}
}

func checkHeader(t *testing.T, header uf2Header, address, blockNo, numBlocks uint32) {
	t.Helper()
	if header.magic0 != MagicStart0 {
		t.Errorf("MagicStart0 = 0x%08X，期望 0x%08X", header.magic0, MagicStart0)
	}
	if header.magic1 != MagicStart1 {
		t.Errorf("MagicStart1 = 0x%08X，期望 0x%08X", header.magic1, MagicStart1)
	}
	if header.flags != FlagFamilyIDPresent {
		t.Errorf("Flags = 0x%08X，期望 0x%08X", header.flags, FlagFamilyIDPresent)
	}
	if header.address != address {
		t.Errorf("目标地址 = 0x%08X，期望 0x%08X", header.address, address)
	}
	if header.payloadSize != PayloadSize {
		t.Errorf("载荷长度 = %d，期望 %d", header.payloadSize, PayloadSize)
	}
	if header.blockNo != blockNo {
		t.Errorf("块序号 = %d，期望 %d", header.blockNo, blockNo)
	}
	if header.numBlocks != numBlocks {
		t.Errorf("总块数 = %d，期望 %d", header.numBlocks, numBlocks)
	}
	if header.familyID != FamilyID {
		t.Errorf("FamilyID = 0x%08X，期望 0x%08X", header.familyID, FamilyID)
	}
	if header.magicEnd != MagicEnd {
		t.Errorf("MagicEnd = 0x%08X，期望 0x%08X", header.magicEnd, MagicEnd)
	}
}

func checkBlockBody(t *testing.T, block, payload []byte) {
	t.Helper()
	if len(payload) > PayloadSize {
		t.Fatalf("测试载荷超过 %d 字节", PayloadSize)
	}

	got := block[headerSize : headerSize+PayloadSize]
	if !bytes.Equal(got[:len(payload)], payload) {
		t.Errorf("载荷内容不匹配")
	}
	for i := len(payload); i < PayloadSize; i++ {
		if got[i] != 0xFF {
			t.Fatalf("载荷补齐字节 [%d] = 0x%02X，期望 0xFF", i, got[i])
		}
	}
	for i := headerSize + PayloadSize; i < BlockSize-4; i++ {
		if block[i] != 0x00 {
			t.Fatalf("数据区剩余字节 [%d] = 0x%02X，期望 0x00", i, block[i])
		}
	}
}

func TestValidateAppImage(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		base    uint32
		wantErr bool
	}{
		{"合法镜像", imageWith(0x20020000, AppStart|0x101, 1024), AppStart, false},
		{"最短合法镜像", imageWith(RAMStart, AppStart|1, 8), AppStart, false},
		{"SP 下边界", imageWith(RAMStart, AppStart|0x201, 64), AppStart, false},
		{"SP 上边界", imageWith(RAMEnd, AppStart|0x201, 64), AppStart, false},
		{"自定义基址", imageWith(0x20001000, 0x08020101, 512), 0x08020000, false},
		{"刚好达到 App 区上限", imageWith(0x20020000, AppStart|0x101, int(AppMaxSize)), AppStart, false},
		{"空镜像", nil, AppStart, true},
		{"不足 8 字节向量表", make([]byte, 7), AppStart, true},
		{"SP 低于 RAM", imageWith(RAMStart-1, AppStart|1, 64), AppStart, true},
		{"SP 高于 RAM", imageWith(RAMEnd+1, AppStart|1, 64), AppStart, true},
		{"Reset 低于基址", imageWith(0x20020000, AppStart-2, 64), AppStart, true},
		{"Reset 等于 AppEnd", imageWith(0x20020000, AppEnd|1, 64), AppStart, true},
		{"Reset 超出 AppEnd", imageWith(0x20020000, AppEnd+3, 64), AppStart, true},
		{"Reset 非 Thumb 地址", imageWith(0x20020000, AppStart, 64), AppStart, true},
		{"Reset 低于自定义基址", imageWith(0x20020000, AppStart|0x101, 64), 0x08020000, true},
		{"镜像超过 App 区上限", imageWith(0x20020000, AppStart|0x101, int(AppMaxSize)+1), AppStart, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateAppImage(tt.data, tt.base)
			if tt.wantErr && err == nil {
				t.Fatal("期望校验失败，实际通过")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("期望校验通过，实际失败: %v", err)
			}
		})
	}
}

func TestEncodeBinToUF2SingleBlock(t *testing.T) {
	data := imageWith(0x20020000, AppStart|0x101, 100)
	encoded, blocks, err := EncodeBinToUF2(data, AppStart)
	if err != nil {
		t.Fatalf("生成 UF2 失败: %v", err)
	}
	if blocks != 1 {
		t.Fatalf("块数 = %d，期望 1", blocks)
	}
	if len(encoded) != BlockSize {
		t.Fatalf("文件长度 = %d，期望 %d", len(encoded), BlockSize)
	}

	block := encoded[:BlockSize]
	checkHeader(t, decodeHeader(t, block), AppStart, 0, 1)
	checkBlockBody(t, block, data)
}

func TestEncodeBinToUF2MultipleBlocks(t *testing.T) {
	data := imageWith(0x20020000, AppStart|0x101, 600)
	encoded, blocks, err := EncodeBinToUF2(data, AppStart)
	if err != nil {
		t.Fatalf("生成 UF2 失败: %v", err)
	}
	if blocks != 3 {
		t.Fatalf("块数 = %d，期望 3", blocks)
	}
	if len(encoded) != blocks*BlockSize {
		t.Fatalf("文件长度 = %d，期望 %d", len(encoded), blocks*BlockSize)
	}

	for index := 0; index < blocks; index++ {
		block := encoded[index*BlockSize : (index+1)*BlockSize]
		checkHeader(t, decodeHeader(t, block), AppStart+uint32(index*PayloadSize), uint32(index), uint32(blocks))

		start := index * PayloadSize
		end := start + PayloadSize
		if end > len(data) {
			end = len(data)
		}
		checkBlockBody(t, block, data[start:end])
	}

	tail := encoded[2*BlockSize : 3*BlockSize]
	if got := binary.LittleEndian.Uint32(tail[12:16]); got != AppStart+512 {
		t.Fatalf("第三块地址 = 0x%08X，期望 0x%08X", got, AppStart+512)
	}
	if !bytes.Equal(tail[headerSize:headerSize+88], data[512:]) {
		t.Fatal("第三块有效载荷内容不匹配")
	}
	for i := headerSize + 88; i < headerSize+PayloadSize; i++ {
		if tail[i] != 0xFF {
			t.Fatalf("第三块补齐字节 [%d] = 0x%02X，期望 0xFF", i, tail[i])
		}
	}
}

func TestEncodeBinToUF2RejectsInvalid(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		base uint32
	}{
		{"空镜像", nil, AppStart},
		{"SP 越界", imageWith(0x30000000, AppStart|1, 256), AppStart},
		{"Reset 越界", imageWith(0x20020000, AppEnd+1, 256), AppStart},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, blocks, err := EncodeBinToUF2(tt.data, tt.base)
			if err == nil {
				t.Fatal("期望生成失败，实际成功")
			}
			if encoded != nil {
				t.Fatalf("失败时不应返回数据，实际 %d 字节", len(encoded))
			}
			if blocks != 0 {
				t.Fatalf("失败时块数应为 0，实际 %d", blocks)
			}
		})
	}
}

func TestBinFileToUF2File(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "app.bin")
	uf2Path := filepath.Join(dir, "app.uf2")
	data := imageWith(0x20020000, AppStart|0x101, 700)

	if err := os.WriteFile(binPath, data, 0o644); err != nil {
		t.Fatalf("写入测试镜像失败: %v", err)
	}

	blocks, err := BinFileToUF2File(binPath, uf2Path, AppStart)
	if err != nil {
		t.Fatalf("转换失败: %v", err)
	}

	want, wantBlocks, err := EncodeBinToUF2(data, AppStart)
	if err != nil {
		t.Fatalf("准备期望数据失败: %v", err)
	}
	if blocks != wantBlocks {
		t.Fatalf("块数 = %d，期望 %d", blocks, wantBlocks)
	}

	got, err := os.ReadFile(uf2Path)
	if err != nil {
		t.Fatalf("读取 UF2 失败: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("UF2 文件内容与 EncodeBinToUF2 不一致（实际 %d 字节，期望 %d 字节）", len(got), len(want))
	}
}

func TestBinFileToUF2FileRejectsInvalidImage(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "app.bin")
	uf2Path := filepath.Join(dir, "app.uf2")

	if err := os.WriteFile(binPath, []byte{0xAA, 0x55}, 0o644); err != nil {
		t.Fatalf("写入测试镜像失败: %v", err)
	}
	if _, err := BinFileToUF2File(binPath, uf2Path, AppStart); err == nil {
		t.Fatal("非法镜像应当转换失败")
	}
	if _, err := os.Stat(uf2Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("转换失败时不应生成 UF2 文件: %v", err)
	}
}

func TestBinFileToUF2FileMissingInput(t *testing.T) {
	dir := t.TempDir()
	if _, err := BinFileToUF2File(filepath.Join(dir, "missing.bin"), filepath.Join(dir, "out.uf2"), AppStart); err == nil {
		t.Fatal("输入文件不存在时应当返回错误")
	}
}

func TestFindVolumeByLabelMissing(t *testing.T) {
	if root, err := FindVolumeByLabel("uf2-test-missing-label"); err == nil {
		t.Fatalf("不存在的卷标不应返回盘符: %s", root)
	}
}

func TestFindVolumeByLabelEmpty(t *testing.T) {
	if _, err := FindVolumeByLabel("  "); err == nil {
		t.Fatal("空卷标应当返回错误")
	}
}

func TestFindVolumeByLabelCaseInsensitive(t *testing.T) {
	label, ok := readVolumeLabel(`C:\`)
	if !ok || strings.TrimSpace(label) == "" {
		t.Skip("C 盘没有卷标，跳过大小写匹配测试")
	}

	root, err := FindVolumeByLabel(strings.ToLower(strings.TrimSpace(label)))
	if err != nil {
		t.Fatalf("按小写卷标查找失败: %v", err)
	}
	got, ok := readVolumeLabel(root)
	if !ok || !strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(label)) {
		t.Fatalf("返回的盘符 %s 卷标不匹配", root)
	}
}

func TestWaitForVolumeTimeout(t *testing.T) {
	start := time.Now()
	if _, err := WaitForVolume(context.Background(), "uf2-test-missing-label", time.Millisecond); err == nil {
		t.Fatal("等待不存在的卷标应当超时")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("超时等待耗时过长: %s", elapsed)
	}
}

func TestWaitForVolumeCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := WaitForVolume(ctx, "uf2-test-missing-label", time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("期望 context.Canceled，实际 %v", err)
	}
}

func TestWaitForVolumeGoneMissing(t *testing.T) {
	if !WaitForVolumeGone(context.Background(), "uf2-test-missing-label", time.Second) {
		t.Fatal("不存在的卷标应当视为已消失")
	}
}
