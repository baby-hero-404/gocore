package database

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestResolveLogger_IgnoresRecordNotFoundAndHasNoColour(t *testing.T) {
	var buf bytes.Buffer
	l := resolveLoggerTo(&buf, "warn")
	sql := func() (string, int64) { return "SELECT 1", 0 }

	l.Trace(context.Background(), time.Now(), sql, gorm.ErrRecordNotFound)
	if buf.Len() != 0 {
		t.Fatalf("record not found must not be logged: %q", buf.String())
	}
	l.Trace(context.Background(), time.Now(), sql, errors.New("boom"))
	out := buf.String()
	if !strings.Contains(out, "boom") {
		t.Errorf("real errors must still be logged: %q", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("log output must not contain colour escape codes: %q", out)
	}
	// silent level logs nothing at all
	buf.Reset()
	resolveLoggerTo(&buf, "silent").Trace(context.Background(), time.Now(), sql, errors.New("boom"))
	if buf.Len() != 0 {
		t.Errorf("silent logger wrote %q", buf.String())
	}
}

func TestConnect_DefaultLoggerOmitsParameterValues(t *testing.T) {
	var buf bytes.Buffer
	dsn := "file:paramlog?mode=memory&cache=shared"
	db, err := Connect(context.Background(), sqlite.Open(dsn), Config{DSN: dsn}, WithLogger(resolveLoggerTo(&buf, "warn")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	if err := db.Exec("UPDATE missing_table SET password = ? WHERE id = ?", "s3cret", 7).Error; err == nil {
		t.Fatal("expected the statement to fail")
	}
	out := buf.String()
	if !strings.Contains(out, "SET password = ?") {
		t.Errorf("the statement must be logged with placeholders: %q", out)
	}
	if strings.Contains(out, "s3cret") {
		t.Errorf("parameter values must not be logged: %q", out)
	}
}
