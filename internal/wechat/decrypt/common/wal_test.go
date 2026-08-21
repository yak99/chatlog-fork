package common

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type testWALFrame struct {
	pageNumber   uint32
	databaseSize uint32
	fill         byte
}

func TestReadCommittedWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db-wal")
	raw := buildTestWAL(512, []testWALFrame{
		{pageNumber: 2, fill: 0x11},
		{pageNumber: 3, databaseSize: 3, fill: 0x22},
		{pageNumber: 4, fill: 0x33},
	})
	// 破坏最后一个未提交帧；已提交前缀仍应可用。
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ReadCommittedWAL(path, 512)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CheckpointSequence != 1 || snapshot.DatabaseSize != 3 || len(snapshot.Frames) != 2 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	if snapshot.Frames[0].PageNumber != 2 || snapshot.Frames[1].PageNumber != 3 {
		t.Fatalf("unexpected pages: %#v", snapshot.Frames)
	}
}

func TestReadCommittedWALWithoutCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db-wal")
	if err := os.WriteFile(path, buildTestWAL(512, []testWALFrame{{pageNumber: 2, fill: 0x11}}), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ReadCommittedWAL(path, 512)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Frames) != 0 || snapshot.DatabaseSize != 0 {
		t.Fatalf("unexpected uncommitted snapshot: %#v", snapshot)
	}
}

func buildTestWAL(pageSize int, frames []testWALFrame) []byte {
	order := binary.LittleEndian
	header := make([]byte, walHeaderSize)
	binary.BigEndian.PutUint32(header[0:4], walMagicLEChecksum)
	binary.BigEndian.PutUint32(header[4:8], 3007000)
	binary.BigEndian.PutUint32(header[8:12], uint32(pageSize))
	binary.BigEndian.PutUint32(header[12:16], 1)
	binary.BigEndian.PutUint32(header[16:20], 0x11223344)
	binary.BigEndian.PutUint32(header[20:24], 0x55667788)
	s0, s1 := walChecksum(header[:24], order, 0, 0)
	binary.BigEndian.PutUint32(header[24:28], s0)
	binary.BigEndian.PutUint32(header[28:32], s1)

	out := append([]byte(nil), header...)
	for _, frame := range frames {
		frameHeader := make([]byte, walFrameHeaderSize)
		binary.BigEndian.PutUint32(frameHeader[0:4], frame.pageNumber)
		binary.BigEndian.PutUint32(frameHeader[4:8], frame.databaseSize)
		binary.BigEndian.PutUint32(frameHeader[8:12], 0x11223344)
		binary.BigEndian.PutUint32(frameHeader[12:16], 0x55667788)
		page := make([]byte, pageSize)
		for i := range page {
			page[i] = frame.fill
		}
		s0, s1 = walChecksum(frameHeader[:8], order, s0, s1)
		s0, s1 = walChecksum(page, order, s0, s1)
		binary.BigEndian.PutUint32(frameHeader[16:20], s0)
		binary.BigEndian.PutUint32(frameHeader[20:24], s1)
		out = append(out, frameHeader...)
		out = append(out, page...)
	}
	return out
}
