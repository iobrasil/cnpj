package search

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTP(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	Register(mux, dir)
	get := func(raw string, status int, code string) Result {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/empresas?"+raw, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("GET %q: %d %s", raw, w.Code, w.Body.String())
		}
		var body struct {
			Result
			Code    string `json:"erro"`
			Message string `json:"mensagem"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != code ||
			(code != "" && (body.Message == "" || strings.Contains(body.Message, dir))) {
			t.Fatalf("GET %q: %s, %v", raw, w.Body.String(), err)
		}
		return body.Result
	}
	for _, raw := range []string{
		"", "uf=SP&uf=RJ", "uf=SP&municipio=", "uf=SP&status=02", "nome=%zz", "nome=%FFabc",
		"uf=SP&limite=0", "uf=SP&limite=101", "uf=SP&limite=x", "uf=SP&apos=???", "uf=SP&nome=" + strings.Repeat("a", 8192),
	} {
		get(raw, 400, "filtros_invalidos")
	}
	get("uf=SP", 503, "fonte_indisponivel")
	publish(t, dir)
	raw := "nome=a%C3%A7%C3%A3o&cnae=6201501&uf=SP&municipio=7107&situacao=02&porte=01&abertura_de=2026-07-01&abertura_ate=2026-07-01&limite=1"
	first := get(raw, 200, "")
	if len(first.Items) != 1 || first.Items[0].CNPJ != head || first.Next == "" || first.Period != "2026-07" || first.Source == "" {
		t.Fatalf("first page %+v", first)
	}
	last := get(raw+"&apos="+first.Next, 200, "")
	if len(last.Items) != 1 || last.Items[0].CNPJ != alpha || last.Next != "" {
		t.Fatalf("last page %+v", last)
	}
	get("uf=RJ&apos="+first.Next, 400, "filtros_invalidos")
	empty := get("uf=MG", 200, "")
	if empty.Items == nil || len(empty.Items) != 0 || empty.Next != "" {
		t.Fatalf("empty page %+v", empty)
	}
	publish(t, dir)
	get(raw+"&apos="+first.Next, 400, "filtros_invalidos")
}
