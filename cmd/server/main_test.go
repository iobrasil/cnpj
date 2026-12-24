package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iobrasil/cnpj/internal/demo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func request(t *testing.T, h http.Handler, path, body, token string, status int) map[string]any {
	t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s: esperado %d, resposta %d %s", method, path, status, w.Code, w.Body)
	}
	var v map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("JSON inválido %s: %v", path, err)
	}
	return v
}

func TestOfflineWorkflow(t *testing.T) {
	dir := t.TempDir()
	h := handler(dir, "")
	request(t, h, "/healthz", "", "", 200)
	request(t, h, "/readyz", "", "", 503)
	request(t, h, "/v1/cnpj/invalido", "", "", 400)
	request(t, h, "/v1/cnpj/"+demo.Head, "", "", 503)
	if err := demo.Seed(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	if err := demo.Seed(t.Context(), dir); err == nil {
		t.Fatal("reutilizou diretório já ocupado")
	}
	ready := request(t, h, "/readyz", "", "", 200)
	if ready["competencia"] != demo.Period || ready["origem"] != demo.Origin {
		t.Fatal(ready)
	}
	for id, kind := range map[string]string{demo.Head: "1", demo.Branch: "2", demo.Alpha: "1"} {
		dossier := request(t, h, "/v1/cnpj/"+id, "", "", 200)
		if dossier["cnpj"] != id || dossier["tipo"] != kind || dossier["origem"] != demo.Origin || dossier["competencia"] != demo.Period {
			t.Fatal(dossier)
		}
	}
	request(t, h, "/v1/cnpj/00000000000191", "", "", 404)
	results := request(t, h, "/v1/empresas?uf=SP&cnae=6201501&limite=1", "", "", 200)
	if len(results["itens"].([]any)) != 1 || results["proximo"] == "" {
		t.Fatal(results)
	}
	page2 := request(t, h, "/v1/empresas?uf=SP&cnae=6201501&limite=1&apos="+results["proximo"].(string), "", "", 200)
	if len(page2["itens"].([]any)) != 1 || page2["proximo"] != "" {
		t.Fatal(page2)
	}
	search := request(t, h, "/v1/empresas?nome=ipe", "", "", 200)
	if items := search["itens"].([]any); len(items) != 1 || items[0].(map[string]any)["cnpj"] != demo.Alpha {
		t.Fatal(search)
	}
	batch := request(t, h, "/v1/triagem", `{"cnpjs":["00123456000149","00123456000220"]}`, "", 200)
	if len(batch["itens"].([]any)) != 2 {
		t.Fatal(batch)
	}
	for id, expected := range map[string]string{demo.Head: "com_ocorrencias", demo.Branch: "sem_ocorrencias_na_carga"} {
		data := request(t, h, "/v1/cnpj/"+id+"/dossie", "", "", 200)
		var seen bool
		for _, item := range data["fontes"].([]any) {
			source := item.(map[string]any)
			if source["fonte"] == "pncp" {
				seen = true
				if source["status"] != expected || source["cobertura"] != "parcial" {
					t.Fatal(source)
				}
			} else if source["fonte"] == "ceis" || source["fonte"] == "cnep" {
				if source["status"] != "sem_ocorrencias_na_carga" || source["cobertura"] != "completa" {
					t.Fatal(source)
				}
			} else if source["status"] != "indisponivel" {
				t.Fatal(source)
			}
		}
		if !seen {
			t.Fatal("faltou PNCP")
		}
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "local-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("tools: %+v %v", tools, err)
	}
	for name, args := range map[string]map[string]any{"consultar_cnpj": {"cnpj": demo.Alpha}, "buscar_empresas": {"nome": "Ipê"}} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(result.StructuredContent)
		if err != nil || result.IsError || !strings.Contains(string(payload), demo.Alpha) || !strings.Contains(string(payload), demo.Period) {
			t.Fatalf("%s: %s %v", name, payload, err)
		}
	}
}

func TestLocalBrowserAssets(t *testing.T) {
	h := handler(t.TempDir(), "")
	request(t, h, "/", "", "", 200)
	for path, want := range map[string]string{"/": "text/html", "/app.css": "text/css", "/app.js": "text/javascript"} {
		r := httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil)
		r.Header.Set("Accept", "text/html")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), want) || w.Body.Len() == 0 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
			t.Fatalf("%s: %d %v", path, w.Code, w.Header())
		}
	}
}

func TestLocalAccessAndLimits(t *testing.T) {
	const token = "example-for-local-test-only"
	h := handler(t.TempDir(), token)
	request(t, h, "/healthz", "", "", 200)
	request(t, h, "/readyz", "", "", 401)
	request(t, h, "/readyz", "", "wrong", 401)
	request(t, h, "/readyz", "", token, 503)
	request(t, h, "/mcp", "{}", "", 401)
	request(t, h, "/v1/triagem", strings.Repeat("A", (1<<20)+1), token, 413)
	for _, target := range []string{"http://external.example/healthz", "http://127.0.0.1:8080/healthz"} {
		r := httptest.NewRequest(http.MethodGet, target, http.NoBody)
		if localHost(r.Host) {
			r.Header.Set("Origin", "https://external.example")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(target, w.Code)
		}
	}
	if err := serve(t.Context(), "0.0.0.0:0", t.TempDir(), ""); err == nil {
		t.Fatal("escutou em todos os endereços")
	}
	if err := serve(t.Context(), "127.0.0.1:0", t.TempDir(), "short"); err == nil {
		t.Fatal("aceitou token fraco")
	}
	for _, host := range []string{"[::1]:8080", "localhost:8080", "127.0.0.1:8080"} {
		if !localHost(host) {
			t.Fatal(host)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := serve(ctx, "127.0.0.1:0", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
}
