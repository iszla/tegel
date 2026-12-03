package sqlite

import (
	"context"
	"database/sql/driver"
	"time"
)

// rfc3339Connector opens modernc connections that bind time.Time
// parameters as RFC 3339 text (time.RFC3339Nano, in the value's own
// zone), the format other Go SQLite drivers such as ncruces write.
// modernc itself only offers its own formats.
type rfc3339Connector struct {
	dsn string
	drv driver.Driver
}

func (c rfc3339Connector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &timeConn{Conn: conn}, nil
}

func (c rfc3339Connector) Driver() driver.Driver { return c.drv }

// timeConn converts time.Time arguments and passes everything else to the
// modernc connection.
type timeConn struct{ driver.Conn }

var _ interface {
	driver.NamedValueChecker
	driver.ExecerContext
	driver.QueryerContext
	driver.ConnPrepareContext
	driver.ConnBeginTx
	driver.Pinger
	driver.SessionResetter
	driver.Validator
} = (*timeConn)(nil)

// Unwrap returns the modernc connection, for sql.Conn.Raw users.
func (c *timeConn) Unwrap() driver.Conn { return c.Conn }

func (c *timeConn) CheckNamedValue(nv *driver.NamedValue) error {
	if t, ok := nv.Value.(time.Time); ok {
		nv.Value = t.Format(time.RFC3339Nano)
		return nil
	}
	return driver.ErrSkip
}

func (c *timeConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := c.Conn.(driver.ExecerContext); ok {
		return e.ExecContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *timeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if q, ok := c.Conn.(driver.QueryerContext); ok {
		return q.QueryContext(ctx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *timeConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, query)
	}
	return c.Prepare(query)
}

func (c *timeConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if b, ok := c.Conn.(driver.ConnBeginTx); ok {
		return b.BeginTx(ctx, opts)
	}
	return c.Begin() //nolint:staticcheck // fallback for drivers without BeginTx
}

func (c *timeConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *timeConn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *timeConn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}
