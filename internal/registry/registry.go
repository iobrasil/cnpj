// Package registry publishes complete SQLite snapshots and pins each reader
// to a single competence, even when a newer one is being made available.
package registry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	_ "modernc.org/sqlite"
)

var (
	ErrInvalid     = errors.New("entrada inválida")
	ErrNotFound    = errors.New("registro não encontrado")
	ErrUnavailable = errors.New("fonte indisponível")
	snapshotName   = regexp.MustCompile(`^rfb-[0-9]{4}-[0-9]{2}-[0-9]+\.sqlite$`)
)

type Metadata struct {
	Source string `json:"origem"`
	Period string `json:"competencia"`
}

type Snapshot struct {
	DB   *sql.DB
	Meta Metadata
}

func (s *Snapshot) Close() error { return s.DB.Close() }

// Fold produces the same search key at import and query time.
func Fold(s string) string {
	s = strings.ToUpper(strings.Join(strings.Fields(s), " "))
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(s))
}

func connect(path string, readonly bool) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	name := filepath.ToSlash(abs)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	u := url.URL{Scheme: "file", Path: name}
	q := u.Query()
	q.Add("_pragma", "trusted_schema(0)")
	if readonly {
		q.Set("mode", "ro")
		q.Set("immutable", "1")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "cache_size(-65536)")
		q.Add("_pragma", "temp_store(FILE)")
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err == nil {
		if readonly {
			db.SetMaxOpenConns(4)
		} else {
			db.SetMaxOpenConns(1)
		}
	}
	return db, err
}

func openFile(ctx context.Context, path string) (*Snapshot, error) {
	db, err := connect(path, true)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{DB: db}
	if err := db.QueryRowContext(ctx, "SELECT source, period FROM metadata WHERE id=1").Scan(&s.Meta.Source, &s.Meta.Period); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Open never creates a missing database. CURRENT contains a generated basename,
// not a path supplied by a download or by an HTTP caller.
func Open(ctx context.Context, dir string) (*Snapshot, error) {
	data, err := os.ReadFile(filepath.Join(dir, "CURRENT"))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	name := strings.TrimSpace(string(data))
	if !snapshotName.MatchString(name) {
		return nil, fmt.Errorf("%w: CURRENT inválido", ErrUnavailable)
	}
	s, err := openFile(ctx, filepath.Join(dir, name))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return s, nil
}
