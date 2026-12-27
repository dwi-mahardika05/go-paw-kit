// Package db adds pool settings, reader/writer split, transactions and error mapping on top
// of database/sql. Import the driver you use in your service.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
)

type Config struct {
	Driver    string // "pgx", "mysql", ...
	DSN       string
	ReaderDSN string // optional read replica

	MaxOpen     int           // default 20
	MaxIdle     int           // default 5
	MaxLifetime time.Duration // default 30m
	MaxIdleTime time.Duration // default 5m
}

// DB has a Writer and a Reader; without a replica both are the same pool.
type DB struct{ Writer, Reader *sql.DB }

// Open connects and pings.
func Open(ctx context.Context, c Config) (*DB, error) {
	if c.MaxOpen <= 0 {
		c.MaxOpen = 20
	}
	if c.MaxIdle <= 0 {
		c.MaxIdle = 5
	}
	if c.MaxLifetime <= 0 {
		c.MaxLifetime = 30 * time.Minute
	}
	if c.MaxIdleTime <= 0 {
		c.MaxIdleTime = 5 * time.Minute
	}
	open := func(dsn string) (*sql.DB, error) {
		p, err := sql.Open(c.Driver, dsn)
		if err != nil {
			return nil, err
		}
		p.SetMaxOpenConns(c.MaxOpen)
		p.SetMaxIdleConns(c.MaxIdle)
		p.SetConnMaxLifetime(c.MaxLifetime)
		p.SetConnMaxIdleTime(c.MaxIdleTime)
		if err := p.PingContext(ctx); err != nil {
			_ = p.Close()
			return nil, err
		}
		return p, nil
	}
	w, err := open(c.DSN)
	if err != nil {
		return nil, fmt.Errorf("db: writer: %w", err)
	}
	d := &DB{Writer: w, Reader: w}
	if c.ReaderDSN != "" {
		if d.Reader, err = open(c.ReaderDSN); err != nil {
			_ = w.Close()
			return nil, fmt.Errorf("db: reader: %w", err)
		}
	}
	return d, nil
}

// Ping fits health.Check.
func (d *DB) Ping(ctx context.Context) error {
	err := d.Writer.PingContext(ctx)
	if d.Reader != d.Writer {
		err = errors.Join(err, d.Reader.PingContext(ctx))
	}
	return err
}

func (d *DB) Close() error {
	err := d.Writer.Close()
	if d.Reader != d.Writer {
		err = errors.Join(err, d.Reader.Close())
	}
	return err
}

// WithTx commits when fn returns nil and rolls back on error or panic.
func WithTx(ctx context.Context, p *sql.DB, opts *sql.TxOptions, fn func(*sql.Tx) error) error {
	tx, err := p.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no-op after Commit
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// IsDuplicate reports a unique-constraint violation from PostgreSQL (pgx, lib/pq) or MySQL.
func IsDuplicate(err error) bool {
	if err == nil {
		return false
	}
	var pg interface{ SQLState() string }
	if errors.As(err, &pg) {
		return pg.SQLState() == "23505"
	}
	// The MySQL driver exposes no method for the code, only the message.
	return strings.Contains(err.Error(), "Error 1062")
}

// MapError turns "no rows" into 404 and duplicates into 409. Other errors pass through.
func MapError(err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return apperr.NotFound("not found").Wrap(err)
	case IsDuplicate(err):
		return apperr.Conflict("already exists").Wrap(err)
	}
	return err
}
