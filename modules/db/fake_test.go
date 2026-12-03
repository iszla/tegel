package db_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"sync"
)

// fakeConnector is a minimal database/sql driver recording transactions.
type fakeConnector struct {
	mu        sync.Mutex
	pingFails int // number of pings that fail before succeeding
	pings     int
	commits   int
	rollbacks int
}

func (c *fakeConnector) Connect(context.Context) (driver.Conn, error) { return &fakeConn{c: c}, nil }
func (c *fakeConnector) Driver() driver.Driver                        { return nil }

func (c *fakeConnector) stats() (pings, commits, rollbacks int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pings, c.commits, c.rollbacks
}

type fakeConn struct{ c *fakeConnector }

func (f *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (f *fakeConn) Close() error                        { return nil }
func (f *fakeConn) Begin() (driver.Tx, error)           { return &fakeTx{c: f.c}, nil }

func (f *fakeConn) Ping(context.Context) error {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	f.c.pings++
	if f.c.pings <= f.c.pingFails {
		return driver.ErrBadConn
	}
	return nil
}

func (f *fakeConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}

type fakeTx struct{ c *fakeConnector }

func (t *fakeTx) Commit() error {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	t.c.commits++
	return nil
}

func (t *fakeTx) Rollback() error {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	t.c.rollbacks++
	return nil
}
