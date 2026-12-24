package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "pncp.jsonl")
	data := filepath.Join(dir, "dados")
	args := []string{"-input", input, "-data", data}
	for _, invalid := range [][]string{nil, {"-input", input}, {"-data", data}, args} {
		if err := run(t.Context(), invalid); err == nil {
			t.Fatal("aceitou entrada ausente")
		}
	}
	const file = `{"fonte":"pncp","origem":"https://pncp.gov.br/api/consulta/v1/contratos?pagina=1","competencia":"2026-07-01","coletado_em":"2026-07-02T12:34:56Z","cobertura":"parcial","escopo":"Fornecedores PJ do dia"}
{"cnpj":"12ABC34501DE35","referencia":"00000000000191-2-000001/2026","situacao":"Publicado"}
`
	if err := os.WriteFile(input, []byte(file), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(data, "screening.sqlite")); err != nil || info.Size() == 0 {
		t.Fatal(info, err)
	}
}
