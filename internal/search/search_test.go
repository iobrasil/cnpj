package search

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/iobrasil/cnpj/internal/registry"
)

const (
	head      = "00000001000100"
	branch    = "00000001000200"
	trade     = "00000002000100"
	unrelated = "00000003000100"
	alpha     = "ABC00004000100"
	activity  = "6201501"
)

func publish(t *testing.T, dir string) {
	t.Helper()
	meta := registry.Metadata{Source: "https://example.org/base", Period: "2026-07"}
	err := registry.Publish(t.Context(), dir, meta, func(tx *sql.Tx) error {
		for _, c := range [][3]string{
			{"00000001", "Ação   Digital", "01"}, {"00000002", "Serviços", "03"},
			{"00000003", "A%_ Comércio", "05"}, {"ABC00004", "Ação Digital", "01"},
		} {
			if _, err := tx.Exec("INSERT INTO companies(root, name, name_key, size) VALUES(?,?,?,?)", c[0], c[1], registry.Fold(c[1]), c[2]); err != nil {
				return err
			}
		}
		for _, e := range [][8]string{
			{head, "1", "Ação Centro", "02", "2026-07-01", activity, "SP", "7107"},
			{branch, "2", "Loja Norte", "02", "2026-07-31", "4711302", "SP", "6291"},
			{trade, "1", "Ação Centro", "08", "", "4711302", "RJ", "6001"},
			{unrelated, "1", "Loja", "02", "2025-06-01", "4711302", "SP", "7107"},
			{alpha, "1", "Ações", "02", "2026-07-01", activity, "SP", "7107"},
		} {
			if _, err := tx.Exec(`INSERT INTO establishments(cnpj, root, kind, trade_name, trade_key, status, opened, cnae, uf, city)
				VALUES(?,?,?,?,?,?,?,?,?,?)`, e[0], e[0][:8], e[1], e[2], registry.Fold(e[2]), e[3], e[4], e[5], e[6], e[7]); err != nil {
				return err
			}
		}
		_, err := tx.Exec("INSERT INTO secondary_cnaes VALUES(?,?),(?,?),(?,?)", head, activity, branch, activity, trade, activity)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func snapshot(t *testing.T, dir string) *registry.Snapshot {
	t.Helper()
	publish(t, dir)
	snap, err := registry.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { snap.Close() })
	return snap
}

func TestFilterPages(t *testing.T) {
	snap := snapshot(t, t.TempDir())
	for _, tt := range []struct {
		label string
		f     Filters
		want  []string
	}{
		{"either name", Filters{Name: "aÇao"}, []string{trade, head, branch, alpha}},
		{"fold spaces", Filters{Name: "  acao  dÍg "}, []string{head, branch, alpha}},
		{"trade only", Filters{Name: "Loja N"}, []string{branch}},
		{"literal wildcards", Filters{Name: "A%_"}, []string{unrelated}},
		{"literal SQL", Filters{Name: "' OR 1=1 --"}, nil},
		{"activity", Filters{CNAE: activity}, []string{head, branch, trade, alpha}},
		{"suppliers", Filters{CNAE: activity, UF: "sp", Status: "02"}, []string{head, branch, alpha}},
		{"recent", Filters{OpenedFrom: "2026-07-01", OpenedTo: "2026-07-31"}, []string{head, alpha, branch}},
		{"upper excludes missing", Filters{OpenedTo: "2026-07-01"}, []string{unrelated, head, alpha}},
		{"lower", Filters{OpenedFrom: "2026-07-31"}, []string{branch}},
		{"state", Filters{UF: "SP"}, []string{branch, head, unrelated, alpha}},
		{"city", Filters{City: "7107"}, []string{head, unrelated, alpha}},
		{"region", Filters{City: "7107", UF: "SP", Status: "02", Size: "01"}, []string{head, alpha}},
		{"incompatible", Filters{City: "7107", UF: "RJ"}, nil},
		{"status", Filters{Status: "02"}, []string{head, branch, unrelated, alpha}},
		{"size", Filters{Size: "01"}, []string{head, branch, alpha}},
		{"all filters", Filters{Name: "acao", CNAE: activity, UF: "SP", City: "6291", Status: "02", Size: "01", OpenedFrom: "2026-07-01", OpenedTo: "2026-07-31"}, []string{branch}},
	} {
		t.Run(tt.label, func(t *testing.T) {
			f := tt.f
			f.Limit = 1
			var got []string
			for {
				page, err := Find(t.Context(), snap, f)
				if err != nil {
					t.Fatal(err)
				}
				if page.Items == nil || len(page.Items) > 1 || page.Source != snap.Meta.Source || page.Period != snap.Meta.Period {
					t.Fatalf("bad page %+v", page)
				}
				for _, item := range page.Items {
					got = append(got, item.CNPJ)
					match := ""
					if f.CNAE != "" {
						match = "principal"
						if item.CNPJ == branch || item.CNPJ == trade {
							match = "secundario"
						}
					}
					if item.CNAEMatch != match || (item.Kind == "2") != (item.CNPJ == branch) {
						t.Fatalf("bad match %+v", item)
					}
				}
				if page.Next == "" {
					break
				}
				if len(page.Items) == 0 || len(got) >= len(tt.want) {
					t.Fatalf("unexpected cursor after %v", got)
				}
				f.After = page.Next
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCursorScope(t *testing.T) {
	dir := t.TempDir()
	first := snapshot(t, dir)
	page, err := Find(t.Context(), first, Filters{Name: "ação", Limit: 1})
	if err != nil || page.Next == "" {
		t.Fatalf("first page %+v %v", page, err)
	}
	if err := Validate(Filters{Name: "outro", After: page.Next}); !errors.Is(err, registry.ErrInvalid) {
		t.Fatalf("changed filters: %v", err)
	}
	next := Filters{Name: "ACAO", After: page.Next, Limit: 3}
	second := snapshot(t, dir)
	if _, err := Find(t.Context(), second, next); !errors.Is(err, registry.ErrInvalid) {
		t.Fatalf("republished period: %v", err)
	}
	page, err = Find(t.Context(), first, next)
	if err != nil || len(page.Items) != 3 || page.Next != "" || page.Items[0].CNPJ != head {
		t.Fatalf("pinned file: %+v %v", page, err)
	}
}

func TestInvalidBeforeDatabase(t *testing.T) {
	for _, f := range []Filters{
		{}, {Limit: 10}, {Name: "  "}, {Name: "ab"}, {Name: strings.Repeat("a", 151)}, {Name: "a\x00bc"},
		{CNAE: "6201-5/01"}, {City: "1234567"}, {Status: "05"}, {Size: "02"}, {UF: "XX"},
		{OpenedFrom: "2025-02-29"}, {OpenedTo: "0000-01-01"}, {OpenedFrom: "2026-01-02", OpenedTo: "2026-01-01"},
		{UF: "SP", Limit: -1}, {UF: "SP", Limit: 101}, {UF: "SP", After: "bad"}, {UF: "SP", After: strings.Repeat("a", maxCursor+1)},
	} {
		if _, err := Find(t.Context(), nil, f); !errors.Is(err, registry.ErrInvalid) {
			t.Errorf("invalid filters %+v: %v", f, err)
		}
	}
}

func TestCancelled(t *testing.T) {
	snap := snapshot(t, t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Find(ctx, snap, Filters{UF: "SP"}); !errors.Is(err, context.Canceled) || !errors.Is(err, registry.ErrUnavailable) {
		t.Fatalf("cancellation: %v", err)
	}
}
