package v4

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGetMoments(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "db_storage", "sns", "sns.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE SnsTimeLine (tid INTEGER PRIMARY KEY, user_name TEXT, content TEXT, pack_info_buf TEXT)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO SnsTimeLine(tid,user_name,content) VALUES(?,?,?)`, 1, "wxid_test", `<SnsDataItem><TimelineObject><id>1</id><username>wxid_test</username><createTime>1787287174</createTime><contentDesc>命中时间范围</contentDesc><ContentObject><type>1</type></ContentObject></TimelineObject><LocalExtraInfo><nickname>测试用户</nickname></LocalExtraInfo></SnsDataItem>`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	ds, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()

	center := time.Unix(1787287174, 0)
	moments, err := ds.GetMoments(context.Background(), center.Add(-time.Hour), center.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(moments) != 1 || moments[0].Content != "命中时间范围" {
		t.Fatalf("unexpected moments: %#v", moments)
	}

	moments, err = ds.GetMoments(context.Background(), center.Add(time.Hour), center.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(moments) != 0 {
		t.Fatalf("expected no moments outside range, got %#v", moments)
	}
}
