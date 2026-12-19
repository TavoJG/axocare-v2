package main

import (
	"path/filepath"
	"testing"
)

func TestSQLiteSmoke(t *testing.T) {
	path := filepath.Join(t.TempDir(), "smoke.db")
	if e := sqliteSmoke(path); e != nil {
		t.Fatal(e)
	}
	if e := sqliteSmoke(path); e == nil {
		t.Fatal("smoke overwrote an existing database")
	}
}
