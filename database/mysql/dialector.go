package mysql

import (
	"context"
	"database/sql"

	driver "github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// dialector is GORM's MySQL dialector, except that the version query it runs while connecting ends with ctx.
// GORM runs that query without a context, so a server that accepts connections but never answers would block
// forever.
type dialector struct {
	*gormmysql.Dialector
	ctx context.Context
}

func newDialector(ctx context.Context, dsn string) gorm.Dialector {
	parsed, _ := driver.ParseDSN(dsn) // an invalid DSN is reported by Initialize
	return dialector{ctx: ctx, Dialector: &gormmysql.Dialector{Config: &gormmysql.Config{DSN: dsn, DSNConfig: parsed}}}
}

// Initialize opens the pool and leaves db with the plain pool and dialector of GORM.
func (d dialector) Initialize(db *gorm.DB) error {
	pool, err := sql.Open(gormmysql.DefaultDriverName, d.DSN)
	if err != nil {
		return err
	}
	d.Conn = startupPool{DB: pool, ctx: d.ctx}
	err = d.Dialector.Initialize(db)
	d.Conn = nil
	db.ConnPool = pool // also on failure, so that gorm.Open closes it
	db.Dialector = d.Dialector
	return err
}

// startupPool runs single-row queries with ctx instead of the context they are given.
type startupPool struct {
	*sql.DB
	ctx context.Context
}

func (p startupPool) QueryRowContext(_ context.Context, query string, args ...any) *sql.Row {
	return p.DB.QueryRowContext(p.ctx, query, args...) //nolint:contextcheck // replacing the context is the purpose of this type
}
