package common

import (
	"encoding/binary"
	"fmt"
	"os"
)

const (
	walHeaderSize      = 32
	walFrameHeaderSize = 24
	walMagicLEChecksum = 0x377f0682
	walMagicBEChecksum = 0x377f0683
)

// WALFrame 是一个经过 SQLite WAL 校验和验证的数据库页面帧。
type WALFrame struct {
	PageNumber   uint32
	DatabaseSize uint32
	Data         []byte
}

// WALSnapshot 只包含最后一个有效提交帧之前的 WAL 内容。
type WALSnapshot struct {
	PageSize           int
	CheckpointSequence uint32
	DatabaseSize       uint32
	Frames             []WALFrame
}

// ReadCommittedWAL 读取并验证 WAL，只返回已提交的有效帧前缀。
func ReadCommittedWAL(path string, expectedPageSize int) (*WALSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseCommittedWAL(raw, expectedPageSize)
}

// ParseCommittedWAL 验证内存中的 WAL 快照，只返回已提交的有效帧前缀。
func ParseCommittedWAL(raw []byte, expectedPageSize int) (*WALSnapshot, error) {
	if len(raw) < walHeaderSize {
		return &WALSnapshot{PageSize: expectedPageSize}, nil
	}

	magic := binary.BigEndian.Uint32(raw[0:4])
	var checksumOrder binary.ByteOrder
	switch magic {
	case walMagicLEChecksum:
		checksumOrder = binary.LittleEndian
	case walMagicBEChecksum:
		checksumOrder = binary.BigEndian
	default:
		return nil, fmt.Errorf("invalid WAL magic: 0x%x", magic)
	}

	pageSize := int(binary.BigEndian.Uint32(raw[8:12]))
	checkpointSequence := binary.BigEndian.Uint32(raw[12:16])
	if pageSize == 1 {
		pageSize = 65536
	}
	if pageSize <= 0 || pageSize%512 != 0 {
		return nil, fmt.Errorf("invalid WAL page size: %d", pageSize)
	}
	if expectedPageSize > 0 && pageSize != expectedPageSize {
		return nil, fmt.Errorf("WAL page size %d does not match database page size %d", pageSize, expectedPageSize)
	}

	s0, s1 := walChecksum(raw[:24], checksumOrder, 0, 0)
	if s0 != binary.BigEndian.Uint32(raw[24:28]) || s1 != binary.BigEndian.Uint32(raw[28:32]) {
		return nil, fmt.Errorf("invalid WAL header checksum")
	}

	salt1 := binary.BigEndian.Uint32(raw[16:20])
	salt2 := binary.BigEndian.Uint32(raw[20:24])
	frameSize := walFrameHeaderSize + pageSize
	frames := make([]WALFrame, 0, (len(raw)-walHeaderSize)/frameSize)
	lastCommit := 0
	var databaseSize uint32

	for offset := walHeaderSize; offset+frameSize <= len(raw); offset += frameSize {
		header := raw[offset : offset+walFrameHeaderSize]
		if binary.BigEndian.Uint32(header[8:12]) != salt1 || binary.BigEndian.Uint32(header[12:16]) != salt2 {
			break
		}
		pageNumber := binary.BigEndian.Uint32(header[0:4])
		if pageNumber == 0 {
			break
		}
		page := raw[offset+walFrameHeaderSize : offset+frameSize]
		s0, s1 = walChecksum(header[:8], checksumOrder, s0, s1)
		s0, s1 = walChecksum(page, checksumOrder, s0, s1)
		if s0 != binary.BigEndian.Uint32(header[16:20]) || s1 != binary.BigEndian.Uint32(header[20:24]) {
			break
		}

		frame := WALFrame{
			PageNumber:   pageNumber,
			DatabaseSize: binary.BigEndian.Uint32(header[4:8]),
			Data:         append([]byte(nil), page...),
		}
		frames = append(frames, frame)
		if frame.DatabaseSize != 0 {
			lastCommit = len(frames)
			databaseSize = frame.DatabaseSize
		}
	}

	if lastCommit == 0 {
		return &WALSnapshot{PageSize: pageSize, CheckpointSequence: checkpointSequence}, nil
	}
	return &WALSnapshot{
		PageSize:           pageSize,
		CheckpointSequence: checkpointSequence,
		DatabaseSize:       databaseSize,
		Frames:             frames[:lastCommit],
	}, nil
}

func walChecksum(data []byte, order binary.ByteOrder, s0, s1 uint32) (uint32, uint32) {
	for i := 0; i+8 <= len(data); i += 8 {
		s0 += order.Uint32(data[i:i+4]) + s1
		s1 += order.Uint32(data[i+4:i+8]) + s0
	}
	return s0, s1
}
