package registry

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func fixture(name string) func(*sql.Tx) error {
	return func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO companies(root,name) VALUES('00000000',?)", name); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO establishments(cnpj,root) VALUES('00000000000191','00000000')")
		return err
	}
}

func assertSnapshot(t *testing.T, s *Snapshot, period, name string) {
	t.Helper()
	var got string
	if err := s.DB.QueryRow("SELECT name FROM companies WHERE root='00000000'").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != name || s.Meta.Period != period || s.Meta.Source != "teste" {
		t.Fatalf("snapshot divergente: %q %+v", got, s.Meta)
	}
}

func TestPublishKeepsReadersAndRollsBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dados #á & 20%")
	ctx := t.Context()
	if _, err := Open(ctx, dir); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a leitura criou arquivos")
	}
	first := Metadata{Source: "teste", Period: "2026-07"}
	second := Metadata{Source: "teste", Period: "2026-08"}
	if err := Publish(ctx, dir, first, fixture("vigente")); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DB.Exec("DELETE FROM companies"); err == nil {
		t.Fatal("leitor permitiu escrita")
	}
	for name, load := range map[string]func(*sql.Tx) error{
		"vazia": func(*sql.Tx) error { return nil },
		"parcial": func(tx *sql.Tx) error {
			if err := fixture("incompleta")(tx); err != nil {
				return err
			}
			return errors.New("ZIP truncado")
		},
		"raiz ausente": func(tx *sql.Tx) error {
			if err := fixture("órfã")(tx); err != nil {
				return err
			}
			_, err := tx.Exec("INSERT INTO establishments(cnpj,root) VALUES('12345678000195','12345678')")
			return err
		},
		"metadados alterados": func(tx *sql.Tx) error {
			if err := fixture("inconsistente")(tx); err != nil {
				return err
			}
			_, err := tx.Exec("UPDATE metadata SET source='outra'")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Publish(ctx, dir, second, load); err == nil {
				t.Fatal("carga inválida publicada")
			}
			live, err := Open(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			defer live.Close()
			assertSnapshot(t, live, "2026-07", "vigente")
			matches, _ := filepath.Glob(filepath.Join(dir, "rfb-*.sqlite"))
			if len(matches) != 1 {
				t.Fatalf("candidata abandonada: %v", matches)
			}
		})
	}
	if err := Publish(ctx, dir, second, fixture("nova")); err != nil {
		t.Fatal(err)
	}
	assertSnapshot(t, s, "2026-07", "vigente")
	newReader, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer newReader.Close()
	assertSnapshot(t, newReader, "2026-08", "nova")
	if err := Publish(ctx, dir, first, fixture("anterior")); !errors.Is(err, ErrInvalid) {
		t.Fatal("permitiu retrocesso", err)
	}
}

func TestPublishExclusiveAndCancelable(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	meta := Metadata{Source: "teste", Period: "2026-08"}
	err := Publish(ctx, dir, meta, func(tx *sql.Tx) error {
		if err := Publish(ctx, dir, meta, fixture("concorrente")); err == nil {
			t.Fatal("dois escritores")
		}
		if err := fixture("cancelada")(tx); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if err == nil {
		t.Fatal("publicou carga cancelada")
	}
	if _, err := Open(t.Context(), dir); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := Publish(t.Context(), dir, meta, fixture("válida")); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidPointerAndMetadata(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CURRENT"), []byte("../outra.sqlite"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), dir); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	for _, bad := range []Metadata{{Source: "x", Period: "2026-13"}, {Period: "2026-11"}, {Source: "a", Period: "../.."}} {
		if err := Publish(t.Context(), dir, bad, fixture("x")); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
}

func TestFold(t *testing.T) {
	if key := Fold("  São\tJosé  dos   pinha\u0301is  "); key != "SAO JOSE DOS PINHAIS" {
		t.Fatal(key)
	}
}
