package windows

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/sjzar/chatlog/internal/wechat/decrypt/common"
)

func TestV4ApplyWAL(t *testing.T) {
	d := NewV4Decryptor()
	key := make([]byte, common.KeySize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	hexKey := hex.EncodeToString(key)
	salt := []byte("0123456789abcdef")

	page1 := testPlainPage(d.pageSize, d.reserve, true, "main-page-one")
	page2 := testPlainPage(d.pageSize, d.reserve, false, "main-page-two")
	dbPath := filepath.Join(t.TempDir(), "test.db")
	encryptedDB := append(encryptTestPage(d, page1, key, salt, 0, 0x11), encryptTestPage(d, page2, key, salt, 1, 0x22)...)
	if err := os.WriteFile(dbPath, encryptedDB, 0o600); err != nil {
		t.Fatal(err)
	}

	newPage1 := testPlainPage(d.pageSize, d.reserve, true, "wal-page-one")
	newPage2 := testPlainPage(d.pageSize, d.reserve, false, "wal-page-two")
	walPath := dbPath + "-wal"
	wal := buildEncryptedTestWAL(d.pageSize, []encryptedTestWALFrame{
		{pageNumber: 1, data: encryptTestPage(d, newPage1, key, salt, 0, 0x33)},
		{pageNumber: 2, databaseSize: 2, data: encryptTestPage(d, newPage2, key, salt, 1, 0x44)},
	})
	if err := os.WriteFile(walPath, wal, 0o600); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(t.TempDir(), "plain.db")
	output, err := os.Create(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	if err := d.Decrypt(context.Background(), dbPath, hexKey, output); err != nil {
		t.Fatal(err)
	}
	applied, err := d.ApplyWAL(context.Background(), dbPath, wal, hexKey, output)
	if err != nil {
		t.Fatal(err)
	}
	if applied != 2 {
		t.Fatalf("applied = %d, want 2", applied)
	}
	plain, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 2*d.pageSize {
		t.Fatalf("output size = %d", len(plain))
	}
	if string(plain[:len(common.SQLiteHeader)]) != common.SQLiteHeader {
		t.Fatal("missing SQLite header")
	}
	if got := string(plain[100 : 100+len("wal-page-one")]); got != "wal-page-one" {
		t.Fatalf("page one marker = %q", got)
	}
	page2Offset := d.pageSize + 100
	if got := string(plain[page2Offset : page2Offset+len("wal-page-two")]); got != "wal-page-two" {
		t.Fatalf("page two marker = %q", got)
	}
}

func testPlainPage(pageSize, reserve int, first bool, marker string) []byte {
	page := make([]byte, pageSize)
	if first {
		copy(page, []byte(common.SQLiteHeader))
		binary.BigEndian.PutUint16(page[16:18], uint16(pageSize))
		page[18], page[19], page[20] = 2, 2, byte(reserve)
		page[21], page[22], page[23] = 64, 32, 32
		binary.BigEndian.PutUint32(page[28:32], 2)
	}
	copy(page[100:], []byte(marker))
	return page
}

func encryptTestPage(d *V4Decryptor, plain, key, salt []byte, pageNum int64, ivByte byte) []byte {
	encKey, macKey := d.deriveKeys(key, salt)
	offset := 0
	if pageNum == 0 {
		offset = common.SaltSize
	}
	out := make([]byte, d.pageSize)
	if pageNum == 0 {
		copy(out[:common.SaltSize], salt)
	}
	ivStart := d.pageSize - d.reserve
	iv := make([]byte, common.IVSize)
	for i := range iv {
		iv[i] = ivByte
	}
	copy(out[ivStart:ivStart+common.IVSize], iv)
	block, _ := aes.NewCipher(encKey)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out[offset:ivStart], plain[offset:ivStart])
	mac := hmac.New(d.hashFunc, macKey)
	mac.Write(out[offset : ivStart+common.IVSize])
	var pageNo [4]byte
	binary.LittleEndian.PutUint32(pageNo[:], uint32(pageNum+1))
	mac.Write(pageNo[:])
	copy(out[ivStart+common.IVSize:], mac.Sum(nil))
	return out
}

type encryptedTestWALFrame struct {
	pageNumber   uint32
	databaseSize uint32
	data         []byte
}

func buildEncryptedTestWAL(pageSize int, frames []encryptedTestWALFrame) []byte {
	header := make([]byte, 32)
	binary.BigEndian.PutUint32(header[0:4], 0x377f0682)
	binary.BigEndian.PutUint32(header[4:8], 3007000)
	binary.BigEndian.PutUint32(header[8:12], uint32(pageSize))
	binary.BigEndian.PutUint32(header[12:16], 1)
	binary.BigEndian.PutUint32(header[16:20], 0x11223344)
	binary.BigEndian.PutUint32(header[20:24], 0x55667788)
	s0, s1 := testWALChecksum(header[:24], 0, 0)
	binary.BigEndian.PutUint32(header[24:28], s0)
	binary.BigEndian.PutUint32(header[28:32], s1)
	out := append([]byte(nil), header...)
	for _, frame := range frames {
		frameHeader := make([]byte, 24)
		binary.BigEndian.PutUint32(frameHeader[0:4], frame.pageNumber)
		binary.BigEndian.PutUint32(frameHeader[4:8], frame.databaseSize)
		binary.BigEndian.PutUint32(frameHeader[8:12], 0x11223344)
		binary.BigEndian.PutUint32(frameHeader[12:16], 0x55667788)
		s0, s1 = testWALChecksum(frameHeader[:8], s0, s1)
		s0, s1 = testWALChecksum(frame.data, s0, s1)
		binary.BigEndian.PutUint32(frameHeader[16:20], s0)
		binary.BigEndian.PutUint32(frameHeader[20:24], s1)
		out = append(out, frameHeader...)
		out = append(out, frame.data...)
	}
	return out
}

func testWALChecksum(data []byte, s0, s1 uint32) (uint32, uint32) {
	for i := 0; i+8 <= len(data); i += 8 {
		s0 += binary.LittleEndian.Uint32(data[i:i+4]) + s1
		s1 += binary.LittleEndian.Uint32(data[i+4:i+8]) + s0
	}
	return s0, s1
}
