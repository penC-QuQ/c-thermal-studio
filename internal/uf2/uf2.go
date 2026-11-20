package uf2

import (
	"encoding/binary"
	"fmt"
	"os"
)

const (
	MagicStart0         uint32 = 0x0A324655
	MagicStart1         uint32 = 0x9E5D5157
	MagicEnd            uint32 = 0x0AB16F30
	FlagFamilyIDPresent uint32 = 0x00002000
	FamilyID            uint32 = 0x43544852

	AppStart   uint32 = 0x08010000
	AppEnd     uint32 = 0x080FF800
	AppMaxSize        = AppEnd - AppStart

	RAMStart uint32 = 0x20000000
	RAMEnd   uint32 = 0x2007FFFF

	PayloadSize        = 256
	BlockSize          = 512
	DefaultVolumeLabel = "C-THERMAL"

	headerSize = 32
)

// ValidateAppImage 校验 App 向量表与镜像长度是否符合 UF2 升级要求。
func ValidateAppImage(data []byte, base uint32) error {
	if len(data) < 8 {
		return fmt.Errorf("镜像太小（%d 字节），不足 8 字节向量表", len(data))
	}

	sp := binary.LittleEndian.Uint32(data[0:4])
	reset := binary.LittleEndian.Uint32(data[4:8])
	if sp < RAMStart || sp > RAMEnd {
		return fmt.Errorf("SP 0x%08X 不在 0x%08X..0x%08X 范围内", sp, RAMStart, RAMEnd)
	}
	if reset < base || reset >= AppEnd {
		return fmt.Errorf("Reset 向量 0x%08X 不在 0x%08X..0x%08X 范围内", reset, base, AppEnd)
	}
	if reset&1 == 0 {
		return fmt.Errorf("Reset 向量 0x%08X 的 bit0 不为 1（不是 Thumb 地址）", reset)
	}
	if len(data) > int(AppMaxSize) {
		return fmt.Errorf("镜像 %d 字节超过 App 区上限 %d 字节", len(data), AppMaxSize)
	}
	return nil
}

// EncodeBinToUF2 把 App 镜像按 256 字节分块封装为 UF2，返回文件内容与块数。
func EncodeBinToUF2(data []byte, base uint32) ([]byte, int, error) {
	if err := ValidateAppImage(data, base); err != nil {
		return nil, 0, err
	}

	blockCount := (len(data) + PayloadSize - 1) / PayloadSize
	out := make([]byte, blockCount*BlockSize)

	for index := 0; index < blockCount; index++ {
		block := out[index*BlockSize : (index+1)*BlockSize]
		start := index * PayloadSize
		end := start + PayloadSize
		if end > len(data) {
			end = len(data)
		}

		copy(block[headerSize:headerSize+PayloadSize], data[start:end])
		for i := headerSize + (end - start); i < headerSize+PayloadSize; i++ {
			block[i] = 0xFF
		}

		binary.LittleEndian.PutUint32(block[0:4], MagicStart0)
		binary.LittleEndian.PutUint32(block[4:8], MagicStart1)
		binary.LittleEndian.PutUint32(block[8:12], FlagFamilyIDPresent)
		binary.LittleEndian.PutUint32(block[12:16], base+uint32(index*PayloadSize))
		binary.LittleEndian.PutUint32(block[16:20], PayloadSize)
		binary.LittleEndian.PutUint32(block[20:24], uint32(index))
		binary.LittleEndian.PutUint32(block[24:28], uint32(blockCount))
		binary.LittleEndian.PutUint32(block[28:32], FamilyID)
		binary.LittleEndian.PutUint32(block[BlockSize-4:BlockSize], MagicEnd)
	}

	return out, blockCount, nil
}

// BinFileToUF2File 读取 .bin 并写出 UF2 文件，返回块数。
func BinFileToUF2File(binPath, uf2Path string, base uint32) (int, error) {
	data, err := os.ReadFile(binPath)
	if err != nil {
		return 0, fmt.Errorf("读取镜像 %s 失败: %w", binPath, err)
	}

	encoded, blockCount, err := EncodeBinToUF2(data, base)
	if err != nil {
		return 0, fmt.Errorf("生成 UF2 失败: %w", err)
	}

	if err := os.WriteFile(uf2Path, encoded, 0o644); err != nil {
		return 0, fmt.Errorf("写入 UF2 %s 失败: %w", uf2Path, err)
	}
	return blockCount, nil
}
