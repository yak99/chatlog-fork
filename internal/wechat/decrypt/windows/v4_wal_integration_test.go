package windows

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestV4ApplyRealWAL(t *testing.T) {
	dbPath := os.Getenv("CHATLOG_TEST_DB")
	hexKey := os.Getenv("CHATLOG_TEST_KEY")
	if dbPath == "" || hexKey == "" {
		t.Skip("set CHATLOG_TEST_DB and CHATLOG_TEST_KEY to run the real database test")
	}

	d := NewV4Decryptor()
	outputPath := filepath.Join(t.TempDir(), "sns.db")
	output, err := os.Create(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Decrypt(context.Background(), dbPath, hexKey, output); err != nil {
		_ = output.Close()
		t.Fatal(err)
	}
	applied := 0
	if wal, readErr := os.ReadFile(dbPath + "-wal"); readErr == nil {
		applied, err = d.ApplyWAL(context.Background(), dbPath, wal, hexKey, output)
		if err != nil {
			_ = output.Close()
			t.Fatal(err)
		}
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("sqlite3", outputPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		t.Fatal(err)
	}
	if check != "ok" {
		t.Fatalf("quick_check = %q", check)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM SnsTimeLine").Scan(&count); err != nil {
		t.Fatal(err)
	}
	t.Logf("applied_frames=%d timeline_rows=%d quick_check=%s", applied, count, check)
}
