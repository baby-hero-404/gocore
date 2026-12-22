package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/baby-hero-404/gocore/stderr"
)

// stateErr mimics a driver error carrying a SQLSTATE, such as pgconn.PgError.
type stateErr string

func (e stateErr) Error() string    { return "server error " + string(e) }
func (e stateErr) SQLState() string { return string(e) }

// messageErr is a server error whose text the test chooses.
type messageErr struct{ state, message string }

func (e messageErr) Error() string    { return e.message }
func (e messageErr) SQLState() string { return e.state }

// serverMessage is a server error without a SQLSTATE, as SQLite reports a trigger's RAISE.
type serverMessage string

func (e serverMessage) Error() string { return string(e) }

func TestSQLState(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"no state", errors.New("x"), ""},
		{"wrapped", fmt.Errorf("a: %w", stateErr("23505")), "23505"},
		{"through WrapError", WrapError(stateErr("23505")), "23505"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SQLState(tt.err); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsUnavailable(t *testing.T) {
	closed, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"statement error", stateErr("42601"), false},
		{"unique violation", stateErr("23505"), false},
		{"expired context", context.DeadlineExceeded, false},
		{"connection exception", stateErr("08006"), true},
		{"starting up", stateErr("57P03"), true},
		{"too many connections", stateErr("53300"), true},
		{"bad connection", driver.ErrBadConn, true},
		{"cut connection", io.ErrUnexpectedEOF, true},
		{"reset", fmt.Errorf("write: %w", syscall.ECONNRESET), true},
		{"dial error", &net.OpError{Op: "dial", Err: errors.New("no route to host")}, true},
		{"dial timeout", &net.OpError{Op: "dial", Err: syscall.ETIMEDOUT}, true},
		{"read timeout is a slow statement", &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, false},
		{"dns error", &net.DNSError{Err: "no such host"}, true},
		{"closed pool", closed.PingContext(context.Background()), true},
		{"statement error mentioning a closed connection", messageErr{"42601", `syntax error at "x": conn closed`}, false},
		{"message quoting the phrase without a state", errors.New("Error 1064: syntax error near 'conn closed' at line 1"), false},
		{"connection exception with the phrase", messageErr{"08003", "conn closed"}, true},
		{"closed pool wrapped by stderr", stderr.Wrap(stderr.CodeUnavailable, closed.PingContext(context.Background()), "database ping failed"), true},
		{"closed pool joined with another error", errors.Join(errors.New("x"), closed.PingContext(context.Background())), true},
		{"closed pgx connection", fmt.Errorf("failed to deallocate cached statement(s): %w", errors.New("conn closed")), true},
		{"server message that is exactly the phrase", serverMessage("conn closed"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsUnavailable(tt.err); got != tt.want {
				t.Errorf("IsUnavailable(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
