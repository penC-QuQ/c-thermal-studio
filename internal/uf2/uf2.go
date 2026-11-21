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

	headerSize       = 32
	maxUF2Blocks     = (AppMaxSize + PayloadSize - 1) / PayloadSize
	maxUF2Size       = int(maxUF2Blocks) * BlockSize
	flagNotMainFlash = 0x00000001
)

// ValidateUF2 校验 UF2 的魔数、family、块序号、地址范围与总大小。
func ValidateUF2(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("UF2 文件为空")
	}
	if len(data)%BlockSize != 0 {
		return fmt.Errorf("UF2 文件长度 %d 不是 %d 字节的整数倍", len(data), BlockSize)
	}

	blocks := len(data) / BlockSize
	if blocks > int(maxUF2Blocks) {
		return fmt.Errorf("UF2 总大小 %d 字节超过 App 区上限 %d 字节", len(data), maxUF2Size)
	}

	first := data[:BlockSize]
	totalBlocks := binary.LittleEndian.Uint32(first[24:28])
	if totalBlocks == 0 {
		return fmt.Errorf("UF2 首块声明的总块数为 0")
	}
	if int(totalBlocks) != blocks {
		return fmt.Errorf("UF2 总块数声明 %d 与实际块数 %d 不一致", totalBlocks, blocks)
	}

	expectedAddress := uint64(AppStart)
	for index := 0; index < blocks; index++ {
		block := data[index*BlockSize : (index+1)*BlockSize]
		if err := validateUF2Block(block, uint32(index), totalBlocks, expectedAddress); err != nil {
			return err
		}
		expectedAddress += PayloadSize
	}
	return nil
}

func validateUF2Block(block []byte, index, totalBlocks uint32, expectedAddress uint64) error {
	if got := binary.LittleEndian.Uint32(block[0:4]); got != MagicStart0 {
		return fmt.Errorf("第 %d 块魔数 0x%08X 无效（期望 0x%08X）", index, got, MagicStart0)
	}
	if got := binary.LittleEndian.Uint32(block[4:8]); got != MagicStart1 {
		return fmt.Errorf("第 %d 块魔数 0x%08X 无效（期望 0x%08X）", index, got, MagicStart1)
	}
	if got := binary.LittleEndian.Uint32(block[BlockSize-4 : BlockSize]); got != MagicEnd {
		return fmt.Errorf("第 %d 块结束魔数 0x%08X 无效（期望 0x%08X）", index, got, MagicEnd)
	}

	flags := binary.LittleEndian.Uint32(block[8:12])
	if flags&FlagFamilyIDPresent == 0 {
		return fmt.Errorf("第 %d 块未标记 familyID", index)
	}
	if flags&flagNotMainFlash != 0 {
		return fmt.Errorf("第 %d 块标记为非主 Flash，不能用于升级", index)
	}
	if got := binary.LittleEndian.Uint32(block[28:32]); got != FamilyID {
		return fmt.Errorf("第 %d 块 familyID 0x%08X 不匹配（期望 0x%08X）", index, got, FamilyID)
	}

	if got := binary.LittleEndian.Uint32(block[16:20]); got != PayloadSize {
		return fmt.Errorf("第 %d 块 payload 大小 %d 无效（期望 %d）", index, got, PayloadSize)
	}
	if got := binary.LittleEndian.Uint32(block[20:24]); got != index {
		return fmt.Errorf("第 %d 块块序号为 %d，序号不连续", index, got)
	}
	if got := binary.LittleEndian.Uint32(block[24:28]); got != totalBlocks {
		return fmt.Errorf("第 %d 块总块数 %d 与首块 %d 不一致", index, got, totalBlocks)
	}

	address := uint64(binary.LittleEndian.Uint32(block[12:16]))
	if address != expectedAddress {
		return fmt.Errorf("第 %d 块地址 0x%08X 不连续（期望 0x%08X）", index, address, expectedAddress)
	}
	if address < uint64(AppStart) || address+PayloadSize > uint64(AppEnd) {
		return fmt.Errorf("第 %d 块地址 0x%08X 超出 App 区 0x%08X..0x%08X", index, address, AppStart, AppEnd)
	}
	return nil
}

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
