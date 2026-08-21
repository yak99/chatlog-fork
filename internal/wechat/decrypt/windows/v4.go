package windows

import (
	"context"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"

	"github.com/sjzar/chatlog/internal/errors"
	"github.com/sjzar/chatlog/internal/wechat/decrypt/common"

	"golang.org/x/crypto/pbkdf2"
)

// V4 版本特定常量
const (
	V4IterCount    = 256000
	HmacSHA512Size = 64
)

// V4Decryptor 实现Windows V4版本的解密器
type V4Decryptor struct {
	// V4 特定参数
	iterCount int
	hmacSize  int
	hashFunc  func() hash.Hash
	reserve   int
	pageSize  int
	version   string
}

// NewV4Decryptor 创建Windows V4解密器
func NewV4Decryptor() *V4Decryptor {
	hashFunc := sha512.New
	hmacSize := HmacSHA512Size
	reserve := common.IVSize + hmacSize
	if reserve%common.AESBlockSize != 0 {
		reserve = ((reserve / common.AESBlockSize) + 1) * common.AESBlockSize
	}

	return &V4Decryptor{
		iterCount: V4IterCount,
		hmacSize:  hmacSize,
		hashFunc:  hashFunc,
		reserve:   reserve,
		pageSize:  PageSize,
		version:   "Windows v4",
	}
}

// deriveKeys 派生加密密钥和MAC密钥
func (d *V4Decryptor) deriveKeys(key []byte, salt []byte) ([]byte, []byte) {
	// 生成加密密钥
	encKey := pbkdf2.Key(key, salt, d.iterCount, common.KeySize, d.hashFunc)

	// 生成MAC密钥
	macSalt := common.XorBytes(salt, 0x3a)
	macKey := pbkdf2.Key(encKey, macSalt, 2, common.KeySize, d.hashFunc)

	return encKey, macKey
}

// Validate 验证密钥是否有效
func (d *V4Decryptor) Validate(page1 []byte, key []byte) bool {
	if len(page1) < d.pageSize || len(key) != common.KeySize {
		return false
	}

	salt := page1[:common.SaltSize]
	return common.ValidateKey(page1, key, salt, d.hashFunc, d.hmacSize, d.reserve, d.pageSize, d.deriveKeys)
}

// Decrypt 解密数据库
func (d *V4Decryptor) Decrypt(ctx context.Context, dbfile string, hexKey string, output io.Writer) error {
	// 解码密钥
	key, err := hex.DecodeString(hexKey)
	if err != nil {
		return errors.DecodeKeyFailed(err)
	}

	// 打开数据库文件并读取基本信息
	dbInfo, err := common.OpenDBFile(dbfile, d.pageSize)
	if err != nil {
		return err
	}

	// 验证密钥
	if !d.Validate(dbInfo.FirstPage, key) {
		return errors.ErrDecryptIncorrectKey
	}

	// 计算密钥
	encKey, macKey := d.deriveKeys(key, dbInfo.Salt)

	// 打开数据库文件
	dbFile, err := os.Open(dbfile)
	if err != nil {
		return errors.OpenFileFailed(dbfile, err)
	}
	defer dbFile.Close()

	// 写入SQLite头
	_, err = output.Write([]byte(common.SQLiteHeader))
	if err != nil {
		return errors.WriteOutputFailed(err)
	}

	// 处理每一页
	pageBuf := make([]byte, d.pageSize)

	for curPage := int64(0); curPage < dbInfo.TotalPages; curPage++ {
		// 检查是否取消
		select {
		case <-ctx.Done():
			return errors.ErrDecryptOperationCanceled
		default:
			// 继续处理
		}

		// 读取一页
		n, err := io.ReadFull(dbFile, pageBuf)
		if err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				// 处理最后一部分页面
				if n > 0 {
					break
				}
			}
			return errors.ReadFileFailed(dbfile, err)
		}

		// 检查页面是否全为零
		allZeros := true
		for _, b := range pageBuf {
			if b != 0 {
				allZeros = false
				break
			}
		}

		if allZeros {
			// 写入零页面
			_, err = output.Write(pageBuf)
			if err != nil {
				return errors.WriteOutputFailed(err)
			}
			continue
		}

		// 解密页面
		decryptedData, err := common.DecryptPage(pageBuf, encKey, macKey, curPage, d.hashFunc, d.hmacSize, d.reserve, d.pageSize)
		if err != nil {
			return err
		}

		// 写入解密后的页面
		_, err = output.Write(decryptedData)
		if err != nil {
			return errors.WriteOutputFailed(err)
		}
	}

	return nil
}

// ApplyWAL 验证、解密并应用最后一个有效提交帧之前的 WAL 页面。
func (d *V4Decryptor) ApplyWAL(ctx context.Context, dbfile string, walData []byte, hexKey string, output *os.File) (int, error) {
	key, err := hex.DecodeString(hexKey)
	if err != nil {
		return 0, errors.DecodeKeyFailed(err)
	}
	dbInfo, err := common.OpenDBFile(dbfile, d.pageSize)
	if err != nil {
		return 0, err
	}
	if !d.Validate(dbInfo.FirstPage, key) {
		return 0, errors.ErrDecryptIncorrectKey
	}
	snapshot, err := common.ParseCommittedWAL(walData, d.pageSize)
	if err != nil {
		return 0, err
	}
	if len(snapshot.Frames) == 0 {
		return 0, nil
	}

	encKey, macKey := d.deriveKeys(key, dbInfo.Salt)
	for _, frame := range snapshot.Frames {
		select {
		case <-ctx.Done():
			return 0, errors.ErrDecryptOperationCanceled
		default:
		}
		plain, err := common.DecryptPage(
			frame.Data,
			encKey,
			macKey,
			int64(frame.PageNumber-1),
			d.hashFunc,
			d.hmacSize,
			d.reserve,
			d.pageSize,
		)
		if err != nil {
			return 0, fmt.Errorf("decrypt WAL page %d: %w", frame.PageNumber, err)
		}
		if frame.PageNumber == 1 {
			plain = append([]byte(common.SQLiteHeader), plain...)
		}
		if len(plain) != d.pageSize {
			return 0, fmt.Errorf("decrypted WAL page %d has invalid size %d", frame.PageNumber, len(plain))
		}
		if _, err := output.WriteAt(plain, int64(frame.PageNumber-1)*int64(d.pageSize)); err != nil {
			return 0, err
		}
	}

	databaseBytes := int64(snapshot.DatabaseSize) * int64(d.pageSize)
	if err := output.Truncate(databaseBytes); err != nil {
		return 0, err
	}
	var databaseSize [4]byte
	binary.BigEndian.PutUint32(databaseSize[:], snapshot.DatabaseSize)
	if _, err := output.WriteAt(databaseSize[:], 28); err != nil {
		return 0, err
	}
	if err := output.Sync(); err != nil {
		return 0, err
	}
	return len(snapshot.Frames), nil
}

// GetPageSize 返回页面大小
func (d *V4Decryptor) GetPageSize() int {
	return d.pageSize
}

// GetReserve 返回保留字节数
func (d *V4Decryptor) GetReserve() int {
	return d.reserve
}

// GetHMACSize 返回HMAC大小
func (d *V4Decryptor) GetHMACSize() int {
	return d.hmacSize
}

// GetVersion 返回解密器版本
func (d *V4Decryptor) GetVersion() string {
	return d.version
}

// GetIterCount 返回迭代次数（Windows特有）
func (d *V4Decryptor) GetIterCount() int {
	return d.iterCount
}
