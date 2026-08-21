package wechat

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/rs/zerolog/log"

	"github.com/sjzar/chatlog/internal/errors"
	"github.com/sjzar/chatlog/internal/wechat"
	"github.com/sjzar/chatlog/internal/wechat/decrypt"
	decryptcommon "github.com/sjzar/chatlog/internal/wechat/decrypt/common"
	"github.com/sjzar/chatlog/pkg/filemonitor"
	"github.com/sjzar/chatlog/pkg/util"
)

var (
	DebounceTime = 1 * time.Second
	MaxWaitTime  = 10 * time.Second
)

type Service struct {
	conf           Config
	lastEvents     map[string]time.Time
	pendingActions map[string]bool
	walSnapshots   map[string]encryptedWALSnapshot
	walSequence    uint64
	decryptLocks   map[string]*sync.Mutex
	mutex          sync.Mutex
	fm             *filemonitor.FileMonitor
}

type encryptedWALSnapshot struct {
	data               []byte
	version            uint64
	checkpointSequence uint32
	frameCount         int
}

type Config interface {
	GetDataKey() string
	GetDataDir() string
	GetWorkDir() string
	GetPlatform() string
	GetVersion() int
}

func NewService(conf Config) *Service {
	return &Service{
		conf:           conf,
		lastEvents:     make(map[string]time.Time),
		pendingActions: make(map[string]bool),
		walSnapshots:   make(map[string]encryptedWALSnapshot),
		decryptLocks:   make(map[string]*sync.Mutex),
	}
}

// GetWeChatInstances returns all running WeChat instances
func (s *Service) GetWeChatInstances() []*wechat.Account {
	wechat.Load()
	return wechat.GetAccounts()
}

// GetDataKey extracts the encryption key from a WeChat process
func (s *Service) GetDataKey(info *wechat.Account) (string, error) {
	if info == nil {
		return "", fmt.Errorf("no WeChat instance selected")
	}

	key, _, err := info.GetKey(context.Background())
	if err != nil {
		return "", err
	}

	return key, nil
}

func (s *Service) StartAutoDecrypt() error {
	log.Info().Msgf("start auto decrypt, data dir: %s", s.conf.GetDataDir())
	dbGroup, err := filemonitor.NewFileGroup("wechat", s.conf.GetDataDir(), `.*\.db$`, []string{"fts"})
	if err != nil {
		return err
	}
	dbGroup.AddCallback(s.DecryptFileCallback)
	walGroup, err := filemonitor.NewFileGroup("wechat-wal", s.conf.GetDataDir(), `.*\.db-wal$`, []string{"fts"})
	if err != nil {
		return err
	}
	walGroup.AddCallback(s.DecryptFileCallback)

	s.fm = filemonitor.NewFileMonitor()
	if err := s.fm.AddGroup(dbGroup); err != nil {
		return err
	}
	if err := s.fm.AddGroup(walGroup); err != nil {
		return err
	}
	if err := s.fm.Start(); err != nil {
		log.Debug().Err(err).Msg("failed to start file monitor")
		return err
	}
	if walFiles, listErr := walGroup.List(); listErr == nil {
		for _, walFile := range walFiles {
			if s.captureWALSnapshot(walFile) {
				s.queueDecrypt(sourceDBFile(walFile))
			}
		}
	}
	return nil
}

func (s *Service) StopAutoDecrypt() error {
	if s.fm != nil {
		if err := s.fm.Stop(); err != nil {
			return err
		}
	}
	s.fm = nil
	return nil
}

func (s *Service) DecryptFileCallback(event fsnotify.Event) error {
	// Local file system
	// WRITE         "/db_storage/message/message_0.db"
	// WRITE         "/db_storage/message/message_0.db"
	// WRITE|CHMOD   "/db_storage/message/message_0.db"
	// Syncthing
	// REMOVE        "/app/data/db_storage/session/session.db"
	// CREATE        "/app/data/db_storage/session/session.db" ← "/app/data/db_storage/session/.syncthing.session.db.tmp"
	// CHMOD         "/app/data/db_storage/session/session.db"
	if !(event.Op.Has(fsnotify.Write) || event.Op.Has(fsnotify.Create)) {
		return nil
	}

	dbFile := sourceDBFile(event.Name)
	if strings.HasSuffix(event.Name, "-wal") {
		s.captureWALSnapshot(event.Name)
	}
	s.queueDecrypt(dbFile)
	return nil
}

func (s *Service) queueDecrypt(dbFile string) {
	s.mutex.Lock()
	s.lastEvents[dbFile] = time.Now()

	if !s.pendingActions[dbFile] {
		s.pendingActions[dbFile] = true
		s.mutex.Unlock()
		go s.waitAndProcess(dbFile)
	} else {
		s.mutex.Unlock()
	}
}

func sourceDBFile(path string) string {
	return strings.TrimSuffix(path, "-wal")
}

func (s *Service) captureWALSnapshot(walFile string) bool {
	data, err := os.ReadFile(walFile)
	if err != nil {
		return false
	}
	snapshot, err := decryptcommon.ParseCommittedWAL(data, 0)
	if err != nil || len(snapshot.Frames) == 0 {
		return false
	}
	dbFile := sourceDBFile(walFile)
	s.mutex.Lock()
	if existing, ok := s.walSnapshots[dbFile]; ok {
		if existing.checkpointSequence > snapshot.CheckpointSequence ||
			(existing.checkpointSequence == snapshot.CheckpointSequence && existing.frameCount >= len(snapshot.Frames)) {
			s.mutex.Unlock()
			return false
		}
	}
	s.walSequence++
	s.walSnapshots[dbFile] = encryptedWALSnapshot{
		data:               data,
		version:            s.walSequence,
		checkpointSequence: snapshot.CheckpointSequence,
		frameCount:         len(snapshot.Frames),
	}
	s.mutex.Unlock()
	return true
}

func (s *Service) getWALSnapshot(dbFile string) ([]byte, uint64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	snapshot, ok := s.walSnapshots[dbFile]
	if !ok {
		return nil, 0
	}
	return append([]byte(nil), snapshot.data...), snapshot.version
}

func (s *Service) clearWALSnapshot(dbFile string, version uint64) {
	if version == 0 {
		return
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if snapshot, ok := s.walSnapshots[dbFile]; ok && snapshot.version == version {
		delete(s.walSnapshots, dbFile)
	}
}

func (s *Service) currentWALVersion(dbFile string) uint64 {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.walSnapshots[dbFile].version
}

func (s *Service) decryptLock(dbFile string) *sync.Mutex {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	lock, ok := s.decryptLocks[dbFile]
	if !ok {
		lock = &sync.Mutex{}
		s.decryptLocks[dbFile] = lock
	}
	return lock
}

func (s *Service) waitAndProcess(dbFile string) {
	start := time.Now()
	for {
		time.Sleep(DebounceTime)

		s.mutex.Lock()
		lastEventTime := s.lastEvents[dbFile]
		elapsed := time.Since(lastEventTime)
		totalElapsed := time.Since(start)

		if elapsed >= DebounceTime || totalElapsed >= MaxWaitTime {
			s.pendingActions[dbFile] = false
			s.mutex.Unlock()

			log.Debug().Msgf("Processing file: %s", dbFile)
			s.DecryptDBFile(dbFile)
			return
		}
		s.mutex.Unlock()
	}
}

func (s *Service) DecryptDBFile(dbFile string) error {
	lock := s.decryptLock(dbFile)
	lock.Lock()
	defer lock.Unlock()

	decryptor, err := decrypt.NewDecryptor(s.conf.GetPlatform(), s.conf.GetVersion())
	if err != nil {
		return err
	}

	output := filepath.Join(s.conf.GetWorkDir(), dbFile[len(s.conf.GetDataDir()):])
	if err := util.PrepareDir(filepath.Dir(output)); err != nil {
		return err
	}

	outputTemp := output + ".tmp"
	outputFile, err := os.Create(outputTemp)
	if err != nil {
		return fmt.Errorf("failed to create output file: %v", err)
	}
	succeeded := false
	closed := false
	defer func() {
		if !closed {
			_ = outputFile.Close()
		}
		if !succeeded {
			_ = os.Remove(outputTemp)
		}
	}()

	encryptedSource := true
	walData, walVersion := s.getWALSnapshot(dbFile)
	walFile := dbFile + "-wal"
	if len(walData) == 0 {
		walData, _ = os.ReadFile(walFile)
	}
	if err := decryptor.Decrypt(context.Background(), dbFile, s.conf.GetDataKey(), outputFile); err != nil {
		if err == errors.ErrAlreadyDecrypted {
			encryptedSource = false
			input, openErr := os.Open(dbFile)
			if openErr != nil {
				return openErr
			}
			_, copyErr := io.Copy(outputFile, input)
			_ = input.Close()
			if copyErr != nil {
				return copyErr
			}
		} else {
			log.Err(err).Msgf("failed to decrypt %s", dbFile)
			return err
		}
	}

	if encryptedSource && len(walData) > 0 {
		if walDecryptor, ok := decryptor.(decrypt.WALDecryptor); ok {
			applied, applyErr := walDecryptor.ApplyWAL(context.Background(), dbFile, walData, s.conf.GetDataKey(), outputFile)
			if applyErr != nil {
				return fmt.Errorf("apply WAL %s: %w", walFile, applyErr)
			}
			if applied > 0 {
				log.Debug().Msgf("Applied %d committed WAL frames from %s", applied, walFile)
			}
		}
	}
	if err := outputFile.Sync(); err != nil {
		return err
	}
	if currentVersion := s.currentWALVersion(dbFile); currentVersion != walVersion {
		return fmt.Errorf("newer WAL snapshot queued for %s", dbFile)
	}
	if err := outputFile.Close(); err != nil {
		return err
	}
	closed = true
	if err := os.Rename(outputTemp, output); err != nil {
		return err
	}
	succeeded = true
	s.clearWALSnapshot(dbFile, walVersion)
	log.Debug().Msgf("Decrypted %s to %s", dbFile, output)

	return nil
}

func (s *Service) DecryptDBFiles() error {
	dbGroup, err := filemonitor.NewFileGroup("wechat", s.conf.GetDataDir(), `.*\.db$`, []string{"fts"})
	if err != nil {
		return err
	}

	dbFiles, err := dbGroup.List()
	if err != nil {
		return err
	}

	for _, dbFile := range dbFiles {
		if err := s.DecryptDBFile(dbFile); err != nil {
			log.Debug().Msgf("DecryptDBFile %s failed: %v", dbFile, err)
			continue
		}
	}

	return nil
}
