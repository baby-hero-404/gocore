package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"reflect"
	"slices"
	"strings"
	"syscall"

	"github.com/baby-hero-404/gocore/stderr"
	"gorm.io/gorm"
)

// WrapError converts known GORM and database driver errors into standardized stderr.Error types.
func WrapError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return stderr.Wrap(stderr.CodeNotFound, err, "record not found")
	}

	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return stderr.Wrap(stderr.CodeConflict, err, "record already exists")
	}

	// Set by GORM's TranslateError; MySQL and SQLite then report no SQLSTATE to fall back on.
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return stderr.Wrap(stderr.CodeConflict, err, "record is still referenced or refers to a missing record")
	}

	if errors.Is(err, gorm.ErrInvalidTransaction) {
		return stderr.Wrap(stderr.CodeInternal, err, "invalid database transaction")
	}

	switch SQLState(err) {
	case sqlStateUniqueViolation:
		return stderr.Wrap(stderr.CodeConflict, err, "record already exists")
	case sqlStateForeignKeyViolation:
		return stderr.Wrap(stderr.CodeConflict, err, "record is still referenced or refers to a missing record")
	}

	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return stderr.Wrap(stderr.CodeTimeout, err, "database operation timed out")
	}

	if IsUnavailable(err) {
		return stderr.Wrap(stderr.CodeUnavailable, err, "database is unavailable")
	}

	return stderr.Wrap(stderr.CodeDatabaseError, err, "database operation failed")
}

const (
	sqlStateUniqueViolation     = "23505"
	sqlStateForeignKeyViolation = "23503"
	sqlStateTooManyConnections  = "53300"
	sqlStateClassConnection     = "08"  // connection exceptions
	sqlStateClassShutdown       = "57P" // shutdown, crash recovery, starting up, session terminated
)

// SQLState returns the SQLSTATE code the server reported, such as "23505" for a unique violation, or
// "" when err carries none. It works with any driver error that has a SQLState() string method, as
// PostgreSQL's does; the MySQL and SQLite drivers do not.
func SQLState(err error) string {
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		return state.SQLState()
	}
	return ""
}

// IsUnavailable reports whether err means the database cannot be reached or refuses connections, as
// opposed to a failed or slow statement. An expired context alone is not reported, nor is a connection
// attempt, read or write that the caller canceled.
func IsUnavailable(err error) bool {
	if err == nil {
		return false
	}
	state := SQLState(err)
	if state == sqlStateTooManyConnections ||
		strings.HasPrefix(state, sqlStateClassConnection) || strings.HasPrefix(state, sqlStateClassShutdown) {
		return true
	}
	for _, target := range []error{
		sql.ErrConnDone, driver.ErrBadConn, net.ErrClosed, io.ErrUnexpectedEOF,
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EPIPE,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	if !errors.Is(err, context.Canceled) { // the caller gave up, which says nothing about the server
		var opErr *net.OpError
		var dnsErr *net.DNSError
		if errors.As(err, &opErr) && (opErr.Op == "dial" || !opErr.Timeout()) { // a read timeout is a slow statement
			return true
		}
		if errors.As(err, &dnsErr) {
			return true
		}
	}
	return hasConnectionSentinel(err)
}

// hasConnectionSentinel reports whether err wraps one of the connection errors that database/sql, pgx, pgxpool and
// the MySQL driver create with errors.New. The core package may not import the drivers, so it compares
// their text, and only on errors of that plain type: an error sent by the server has a type of its own,
// so a statement whose message happens to be the same text does not match.
func hasConnectionSentinel(err error) bool {
	if reflect.TypeOf(err) == reflect.TypeOf(errors.New("")) {
		switch err.Error() {
		case "sql: database is closed", "conn closed", "closed pool", "invalid connection":
			return true
		}
		return false
	}
	switch wrapper := err.(type) { //nolint:errorlint // walks the chain itself
	case interface{ Unwrap() error }:
		inner := wrapper.Unwrap()
		return inner != nil && hasConnectionSentinel(inner)
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(wrapper.Unwrap(), hasConnectionSentinel)
	}
	return false
}
