package postgres

import (
	"bytes"
	"context"
	"io"
	"net"
	"sync"
	"syscall/js"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// The demo's database (cmd/kipitrek/demo_js.go): PostgreSQL and PostGIS built for the browser, in the same worker. The
// page's kipitPostgres(messages) runs messages of PostgreSQL's protocol and returns its answers.

func dialector(dsn string) (gorm.Dialector, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
	cfg.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		return &pageConn{run: js.Global().Get("kipitPostgres"), closed: make(chan struct{})}, nil
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(1) // it has one session
	return postgres.New(postgres.Config{Conn: db}), nil
}

// pageConn is the connection to it: a write runs at once, its answers wait to be read.
type pageConn struct {
	run     js.Value
	answers bytes.Buffer
	closed  chan struct{}
	close   sync.Once
}

func (c *pageConn) Write(p []byte) (int, error) {
	in := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(in, p)
	out := c.run.Invoke(in)
	n := c.answers.Len()
	c.answers.Write(make([]byte, out.Length()))
	js.CopyBytesToGo(c.answers.Bytes()[n:], out)
	return len(p), nil
}

func (c *pageConn) Read(p []byte) (int, error) {
	if c.answers.Len() == 0 { // nothing comes unasked
		<-c.closed
		return 0, io.EOF
	}
	return c.answers.Read(p)
}

func (c *pageConn) Close() error {
	c.close.Do(func() { close(c.closed) })
	return nil
}

func (*pageConn) LocalAddr() net.Addr              { return &net.UnixAddr{Name: "page"} }
func (*pageConn) RemoteAddr() net.Addr             { return &net.UnixAddr{Name: "page"} }
func (*pageConn) SetDeadline(time.Time) error      { return nil }
func (*pageConn) SetReadDeadline(time.Time) error  { return nil }
func (*pageConn) SetWriteDeadline(time.Time) error { return nil }
