package registry

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed schema.sql
var schema string

//go:embed indexes.sql
var indexes string

// Publish builds a new file, never rewriting the live database. All rows,
// indexes and metadata must commit, and a separate reader must be able to
// open the file, before CURRENT is replaced. A failed import owns only its
// candidate. Older files may still be in use and are retained for rollback.
func Publish(ctx context.Context, dir string, meta Metadata, load func(*sql.Tx) error) error {
	if _, err := time.Parse("2006-01", meta.Period); err != nil || strings.TrimSpace(meta.Source) == "" || load == nil || dir == "" {
		return fmt.Errorf("%w: origem, competência, diretório e carga obrigatórios", ErrInvalid)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	// SQLite's file lock is released by the OS even after an interrupted CLI.
	// Two importers cannot publish over one another. Readers need no lock.
	lock, err := connect(filepath.Join(dir, "publisher.sqlite"), false)
	if err != nil {
		return err
	}
	defer lock.Close()
	if _, err := lock.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("bloquear publicação: %w", err)
	}
	defer lock.ExecContext(context.Background(), "ROLLBACK")
	active, err := Open(ctx, dir)
	if err == nil {
		active.Close()
		if meta.Period < active.Meta.Period {
			return fmt.Errorf("%w: competência %s é anterior à ativa %s", ErrInvalid, meta.Period, active.Meta.Period)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("verificar versão ativa: %w", err)
	}

	f, err := os.CreateTemp(dir, "rfb-"+meta.Period+"-*.sqlite")
	if err != nil {
		return err
	}
	path := f.Name()
	published := false
	defer func() {
		if !published {
			os.Remove(path)
		}
	}()
	if err := f.Close(); err != nil {
		return err
	}
	if err := build(ctx, path, meta, load); err != nil {
		return err
	}
	check, err := openFile(ctx, path)
	if err != nil {
		return fmt.Errorf("reabrir versão candidata: %w", err)
	}
	if err := check.Close(); err != nil {
		return err
	}
	if check.Meta != meta {
		return fmt.Errorf("%w: metadados inconsistentes", ErrInvalid)
	}
	if err := publishPointer(ctx, dir, filepath.Base(path)); err != nil {
		return err
	}
	published = true
	return nil
}

func build(ctx context.Context, path string, meta Metadata, load func(*sql.Tx) error) error {
	db, err := connect(path, false)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("criar tabelas: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO metadata(id,source,period) VALUES(1,?,?)", meta.Source, meta.Period); err != nil {
		return err
	}
	if err := load(tx); err != nil {
		return fmt.Errorf("importar %s: %w", meta.Period, err)
	}
	var ready bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM companies) AND EXISTS(SELECT 1 FROM establishments)").Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return fmt.Errorf("%w: base sem empresas ou estabelecimentos", ErrInvalid)
	}
	if _, err := tx.ExecContext(ctx, indexes); err != nil {
		return fmt.Errorf("criar índices: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmar carga: %w", err)
	}
	return nil
}

func publishPointer(ctx context.Context, dir, name string) error {
	f, err := os.CreateTemp(dir, ".current-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(name + "\n")
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Windows may briefly deny replacement while a reader has CURRENT open.
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err = os.Rename(f.Name(), filepath.Join(dir, "CURRENT"))
		if err == nil || i >= 6 || !errors.Is(err, os.ErrPermission) {
			return err
		}
		time.Sleep((1 << i) * time.Millisecond)
	}
}
