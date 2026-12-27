package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
)

type fake struct{ commits, rollbacks int }

func (f *fake) Open(string) (driver.Conn, error)    { return f, nil }
func (f *fake) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (f *fake) Close() error                        { return nil }
func (f *fake) Begin() (driver.Tx, error)           { return f, nil }
func (f *fake) Commit() error                       { f.commits++; return nil }
func (f *fake) Rollback() error                     { f.rollbacks++; return nil }

type pgErr struct{}

func (pgErr) Error() string    { return "duplicate" }
func (pgErr) SQLState() string { return "23505" }

var f = &fake{}

func init() { sql.Register("kitfake", f) }

func TestWithTx(t *testing.T) {
	*f = fake{}
	ctx := context.Background()
	d, err := Open(ctx, Config{Driver: "kitfake"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_ = WithTx(ctx, d.Writer, nil, func(*sql.Tx) error { return nil })
	_ = WithTx(ctx, d.Writer, nil, func(*sql.Tx) error { return errors.New("x") })
	func() {
		defer func() { _ = recover() }()
		_ = WithTx(ctx, d.Writer, nil, func(*sql.Tx) error { panic("x") })
	}()
	if f.commits != 1 || f.rollbacks != 2 {
		t.Fatal(f.commits, f.rollbacks)
	}
}

func TestMapError(t *testing.T) {
	if !errors.Is(MapError(sql.ErrNoRows), apperr.NotFound("")) || !errors.Is(MapError(pgErr{}), apperr.Conflict("")) {
		t.Fatal("mapping")
	}
	if !IsDuplicate(errors.New("Error 1062 (23000): Duplicate entry")) || IsDuplicate(nil) {
		t.Fatal("duplicate")
	}
}
