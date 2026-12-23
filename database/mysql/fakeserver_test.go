package mysql

import (
	"context"
	"io"
	"net"
	"testing"

	"github.com/baby-hero-404/gocore/database"
	gormmysql "gorm.io/driver/mysql"
)

// fakeServer speaks just enough of the MySQL protocol to log in, ping and answer SELECT VERSION().
func fakeServer(t *testing.T, version string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveMySQL(conn, version)
		}
	}()
	return ln.Addr().String()
}

func serveMySQL(conn net.Conn, version string) {
	defer func() { _ = conn.Close() }()
	send := func(seq byte, payload string) {
		_, _ = conn.Write(append([]byte{byte(len(payload)), byte(len(payload) >> 8), 0, seq}, payload...))
	}
	receive := func() []byte {
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			return nil
		}
		body := make([]byte, int(head[0])|int(head[1])<<8)
		if _, err := io.ReadFull(conn, body); err != nil {
			return nil
		}
		return body
	}
	const ok, eof = "\x00\x00\x00\x02\x00\x00\x00", "\xfe\x00\x00\x02\x00"
	text := func(s string) string { return string(rune(len(s))) + s } // length-encoded, below 128 bytes

	// Capabilities: protocol 4.1, connect with db, secure connection, plugin auth.
	send(0, "\x0a"+version+"\x00"+"\x01\x00\x00\x00"+"12345678\x00"+"\x08\x82"+"\x21"+"\x02\x00"+"\x08\x00"+"\x15"+
		"\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"+"123456789012\x00"+"mysql_native_password\x00")
	if receive() == nil {
		return
	}
	send(2, ok)
	for {
		cmd := receive()
		switch {
		case len(cmd) == 0 || cmd[0] == 0x01: // COM_QUIT
			return
		case cmd[0] == 0x03 && string(cmd[1:]) == "SELECT VERSION()":
			send(1, "\x01")
			send(2, text("def")+text("")+text("")+text("")+text("VERSION()")+text("")+"\x0c\x21\x00\x50\x00\x00\x00\xfd\x00\x00\x00\x00\x00")
			send(3, eof)
			send(4, text(version))
			send(5, eof)
		default:
			send(1, ok)
		}
	}
}

func TestOpen_LeavesThePlainGormDialectorAndPool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cfg := database.Config{DSN: "user:pass@tcp(" + fakeServer(t, "5.7.44") + ")/test", RetryAttempts: 1, LogLevel: "silent"}
	db, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	cancel() // the startup context must not outlive startup

	d, ok := db.Dialector.(*gormmysql.Dialector)
	if !ok || d.Conn != nil {
		t.Fatalf("dialector = %T, want GORM's own without the startup pool", db.Dialector)
	}
	if d.ServerVersion != "5.7.44" || !d.DontSupportRenameColumn {
		t.Errorf("version %q was not used to detect features", d.ServerVersion)
	}
	var version string
	if err := db.Raw("SELECT VERSION()").Row().Scan(&version); err != nil || version != "5.7.44" {
		t.Errorf("query after startup: %q, %v", version, err)
	}
	if got := pool.Stats().MaxOpenConnections; got != 25 {
		t.Errorf("max open connections = %d, want the default 25", got)
	}
}
