package screening

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	maxLine = 16 << 10
	maxFile = 32 << 30
)

const schema = `
CREATE TABLE IF NOT EXISTS loads (
	source TEXT NOT NULL, failed INTEGER NOT NULL,
	origin TEXT NOT NULL, period TEXT NOT NULL, collected TEXT NOT NULL,
	coverage TEXT NOT NULL, scope TEXT NOT NULL,
	PRIMARY KEY (source, failed)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS occurrences (
	source TEXT NOT NULL, cnpj TEXT NOT NULL, reference TEXT NOT NULL,
	status TEXT NOT NULL, url TEXT NOT NULL,
	PRIMARY KEY (source, cnpj, reference, status, url)
) WITHOUT ROWID;`

func openStore(dir string, readonly bool) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(dir, "screening.sqlite"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}
	q := u.Query()
	q.Add("_pragma", "trusted_schema(0)")
	q.Add("_pragma", "busy_timeout(5000)")
	if readonly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Set("_txlock", "immediate")
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

// Import replaces just one source after validating the entire JSONL stream.
// The caller owns input. An explicit outage masks, but keeps, the last good load.
func Import(ctx context.Context, dir string, input io.Reader) error {
	limited := &io.LimitedReader{R: input, N: maxFile + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, maxLine), maxLine)
	var m metadata
	if !scanner.Scan() || !m.parse(scanner.Bytes()) {
		return errors.New("linha 1: metadados inválidos ou ausentes")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db, err := openStore(dir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	if err := replaceLoad(ctx, tx, m); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO occurrences(source,cnpj,reference,status,url)
		VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	line := 1
	for scanner.Scan() {
		line++
		e, ok := parseEvidence(scanner.Bytes())
		if !ok || m.Coverage == unavailable {
			return fmt.Errorf("linha %d: ocorrência inválida ou incompatível com a cobertura", line)
		}
		if _, err := stmt.ExecContext(ctx, m.Source, e.CNPJ, e.Reference, e.Status, e.URL); err != nil {
			return fmt.Errorf("linha %d: %w", line, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("leitura da linha %d: %w", line+1, err)
	}
	if limited.N == 0 {
		return errors.New("arquivo acima do limite de 32 GiB")
	}
	return tx.Commit()
}

func replaceLoad(ctx context.Context, tx *sql.Tx, m metadata) error {
	var previous string
	err := tx.QueryRowContext(ctx, `SELECT collected FROM loads
		WHERE source=? ORDER BY failed DESC LIMIT 1`, m.Source).Scan(&previous)
	if err == nil {
		before, err := time.Parse(time.RFC3339, previous)
		now, _ := time.Parse(time.RFC3339, m.Collected)
		if err != nil || now.Before(before) {
			return errors.New("coleta anterior à última importação da fonte")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	failed := m.Coverage == unavailable
	if !failed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM occurrences WHERE source=?", m.Source); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM loads WHERE source=?", m.Source); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO loads
		(source,failed,origin,period,collected,coverage,scope) VALUES(?,?,?,?,?,?,?)`,
		m.Source, failed, m.Origin, m.Period, m.Collected, m.Coverage, m.Scope)
	return err
}
