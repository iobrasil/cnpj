package screening

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportAtomicity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dados #1")
	good := header("ceis", "completa", "2026-07")
	load(t, dir, good+sample+sample)
	load(t, dir, good+sample)
	load(t, dir, header("cnep", "parcial", "2026-07")+sample)
	before := request(t, dir, endpoint, "", 200)
	initial := decodeReport(t, before)
	if initial.Registry.Status != unavailable || len(initial.Sources[0].Evidence) != 1 {
		t.Fatal(before)
	}

	replacement := header("ceis", "parcial", "2026-08") + strings.Replace(sample, "registro-123", "registro-456", 1)
	for _, bad := range []string{
		replacement + "{", replacement + strings.Repeat("x", maxLine+1),
		replacement + strings.Replace(sample, mainID, mainID[:8], 1),
		replacement + strings.Replace(sample, "{", `{"cnpj":"00000000000272",`, 1),
		replacement + strings.Replace(sample, "{", `{"CNPJ":"00000000000272",`, 1),
		replacement + strings.Replace(sample, mainID, "00000000000192", 1),
		replacement + strings.Replace(sample, "registro-123", "000.000.000-00", 1),
		replacement + strings.Replace(sample, "registro-123", "***000000**", 1),
		replacement + strings.Replace(sample, "registro-123", "contato@example.org", 1),
		replacement + strings.Replace(sample, "registro-123", "\xff", 1),
		replacement + strings.Replace(sample, "https://", "javascript:", 1),
		replacement + strings.Replace(sample, "/123", "/123?token=privado", 1),
		replacement + strings.Replace(sample, "/123", "/123?%61pi_key=privado", 1),
		replacement + strings.Replace(sample, "descricao", "nome", 1),
		header("ceis", "indisponivel", "2026-08") + sample,
		strings.Replace(replacement, "2026-08-01T", "2026-07-31T", 1),
	} {
		err := Import(t.Context(), dir, strings.NewReader(bad))
		if err == nil || strings.Contains(err.Error(), "privado") || strings.Contains(err.Error(), "NÃO EXPOR") {
			t.Fatalf("falha de validação: %v", err)
		}
	}
	if after := request(t, dir, endpoint, "", 200); after != before {
		t.Fatalf("carga alterada após falhas: %s", after)
	}
	load(t, dir, header("ceis", "indisponivel", "2026-08"))
	r := decodeReport(t, request(t, dir, endpoint, "", 200))
	if s := r.Sources[0]; s.Status != unavailable || s.Period != "2026-08" || s.Evidence != nil {
		t.Fatal(s)
	}
	db, err := openStore(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ref string
	if err := db.QueryRow("SELECT reference FROM occurrences WHERE source='ceis'").Scan(&ref); err != nil || ref != "registro-123" {
		t.Fatal(ref, err)
	}
	load(t, dir, replacement)
	r = decodeReport(t, request(t, dir, endpoint, "", 200))
	if len(r.Sources[0].Evidence) != 1 || r.Sources[0].Evidence[0].Reference != "registro-456" || len(r.Sources[1].Evidence) != 1 {
		t.Fatal(r)
	}
}

func TestRejectInvalidHeaders(t *testing.T) {
	h := header("ceis", "parcial", "2026-07")
	dir := t.TempDir()
	for _, data := range []string{"", "null", strings.TrimSpace(h) + "{}",
		header("outra", "completa", "2026-07"), header("ceis", "falsa", "2026-07"),
		header("ceis", "completa", "2026-Q5"), header("ceis", "completa", "2026-02-29"),
		strings.Replace(h, "https://", "https://user:secret@", 1),
		strings.Replace(h, "Amostra PJ", "", 1), strings.Replace(h, "T00:00:00Z", "", 1),
	} {
		if err := Import(t.Context(), dir, strings.NewReader(data)); err == nil {
			t.Fatalf("aceitou metadados inválidos: %s", data)
		}
	}
}

func TestEvidenceLimitAndCancellation(t *testing.T) {
	dir := t.TempDir()
	h := header("ceis", "parcial", "2026-07")
	data := h
	for i := maxEvidence; i >= 0; i-- {
		data += strings.Replace(sample, "registro-123", fmt.Sprintf("r%02d", i), 1)
	}
	load(t, dir, data)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Import(ctx, dir, strings.NewReader(h)); err == nil {
		t.Fatal("aceitou cancelamento")
	}
	s := decodeReport(t, request(t, dir, endpoint, "", 200)).Sources[0]
	if !s.Truncated || len(s.Evidence) != maxEvidence || s.Evidence[0].Reference != "r00" {
		t.Fatal(s)
	}
}

func TestPinnedReadDuringReplacement(t *testing.T) {
	dir := t.TempDir()
	load(t, dir, header("ceis", "completa", "2026-07")+sample)
	db, err := openStore(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	metas, err := readLoads(t.Context(), tx)
	if err != nil {
		t.Fatal(err)
	}
	load(t, dir, header("ceis", "completa", "2026-08"))
	previous := readEvidence(t.Context(), tx, metas["ceis"], mainID)
	current := decodeReport(t, request(t, dir, endpoint, "", 200)).Sources[0]
	if previous.Status != "com_ocorrencias" || previous.Period != "2026-07" ||
		current.Status != "sem_ocorrencias_na_carga" || current.Period != "2026-08" {
		t.Fatal(previous, current)
	}
}

func TestUnreadableStore(t *testing.T) {
	dir := t.TempDir()
	seed(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "screening.sqlite"), []byte("inválido"), 0600); err != nil {
		t.Fatal(err)
	}
	r := decodeReport(t, request(t, dir, endpoint, "", 200))
	for _, s := range r.Sources {
		if s.Status != unavailable || s.Evidence != nil {
			t.Fatal(s)
		}
	}
}
