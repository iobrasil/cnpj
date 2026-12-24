package search

import (
	"strings"
	"testing"
)

func TestIndexPlans(t *testing.T) {
	snap := snapshot(t, t.TempDir())
	for _, tc := range []struct {
		f       Filters
		indexes []string
	}{
		{Filters{Name: "ACAO", CNAE: activity}, []string{"companies_name", "establishments_root", "establishments_trade"}},
		{Filters{CNAE: activity, UF: "SP", Status: "02"}, []string{"establishments_cnae", "secondary_cnaes_code"}},
		{Filters{City: "7107"}, []string{"establishments_city"}},
		{Filters{City: "7107", UF: "SP"}, []string{"establishments_uf_city"}},
		{Filters{UF: "SP"}, []string{"establishments_uf_city"}},
		{Filters{OpenedFrom: "2026-07-01", UF: "SP"}, []string{"establishments_opened"}},
		{Filters{Status: "02"}, []string{"establishments_status"}},
		{Filters{Size: "01"}, []string{"companies_size", "establishments_root"}},
	} {
		tc.f.Limit = 20
		key := head
		switch {
		case tc.f.Name != "":
			key = "ACAO DIGITAL"
		case tc.f.OpenedFrom != "":
			key = "2026-07-02"
		case tc.f.UF != "" && tc.f.City == "" && tc.f.CNAE == "":
			key = "7107"
		case tc.f.Size != "":
			key = head[:8]
		}
		for _, pos := range []cursor{{}, {Key: key, CNPJ: head}} {
			stmt, args := query(tc.f, pos)
			rows, err := snap.DB.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+stmt, args...)
			if err != nil {
				t.Fatal(err)
			}
			var plan []string
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					rows.Close()
					t.Fatal(err)
				}
				plan = append(plan, detail)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			details := strings.Join(plan, "\n")
			t.Log(details)
			for _, name := range tc.indexes {
				if !strings.Contains(details, "INDEX "+name+" (") {
					t.Errorf("missing range lookup on %s:\n%s", name, details)
				}
			}
			if strings.Contains(details, "USE TEMP B-TREE FOR ORDER BY") || strings.Contains(details, "SCAN ") {
				t.Errorf("unexpected full sort or scan:\n%s", details)
			}
			if pos.CNPJ != "" && tc.f.OpenedFrom != "" && !strings.Contains(details, "(opened,cnpj)>(?,?)") {
				t.Errorf("expected a composite seek after the first page:\n%s", details)
			}
		}
	}
}
