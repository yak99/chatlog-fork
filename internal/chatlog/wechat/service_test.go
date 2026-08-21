package wechat

import "testing"

func TestSourceDBFile(t *testing.T) {
	tests := map[string]string{
		`C:\data\sns.db`:       `C:\data\sns.db`,
		`C:\data\sns.db-wal`:   `C:\data\sns.db`,
		`/data/message.db-wal`: `/data/message.db`,
	}
	for input, expected := range tests {
		if got := sourceDBFile(input); got != expected {
			t.Fatalf("sourceDBFile(%q) = %q, want %q", input, got, expected)
		}
	}
}

func TestDecryptLockIsPerDatabase(t *testing.T) {
	s := NewService(nil)
	a1 := s.decryptLock("a.db")
	a2 := s.decryptLock("a.db")
	b := s.decryptLock("b.db")
	if a1 != a2 {
		t.Fatal("same database must reuse the same lock")
	}
	if a1 == b {
		t.Fatal("different databases must use different locks")
	}
}
