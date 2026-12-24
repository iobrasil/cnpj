package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/iobrasil/cnpj/internal/demo"
	"github.com/iobrasil/cnpj/internal/importer"
	"github.com/iobrasil/cnpj/internal/screening"
)

// TestCollectorContract is opt-in. Run the independently built files-crawler
// executables against a loopback DAV share and a synthetic PNCP page.
func TestCollectorContract(t *testing.T) {
	bin := os.Getenv("IOBRASIL_CRAWLER_BIN")
	if bin == "" {
		t.Skip("defina IOBRASIL_CRAWLER_BIN para testar os dois repositórios juntos")
	}
	run := func(cmd string, args ...string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			cmd += ".exe"
		}
		executable, err := filepath.Abs(filepath.Join(bin, cmd))
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), executable, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", cmd, err, out)
		}
	}
	files, err := demo.Inventory()
	if err != nil {
		t.Fatal(err)
	}
	var downloads atomic.Int32
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/" + demo.Period + "/"
		if r.Method == "PROPFIND" && r.URL.Path == prefix && r.Header.Get("Depth") == "1" {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusMultiStatus)
			fmt.Fprint(w, `<d:multistatus xmlns:d="DAV:">`)
			for name, body := range files {
				fmt.Fprintf(w, `<d:response><d:href>%s%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength><d:getetag>"v1"</d:getetag></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, prefix, name, len(body))
			}
			fmt.Fprint(w, "</d:multistatus>")
			return
		}
		if body, ok := files[strings.TrimPrefix(r.URL.Path, prefix)]; ok && r.Method == "GET" {
			downloads.Add(1)
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write(body)
			return
		}
		http.NotFound(w, r)
	}))
	defer dav.Close()
	data, archives := t.TempDir(), t.TempDir()
	var current string
	for i := 0; i < 2; i++ {
		run("receita", "-origem", dav.URL, "-competencia", demo.Period, "-out", archives, "-tentativas", "1")
		if err := importer.Run(t.Context(), filepath.Join(archives, "latest.json"), data); err != nil {
			t.Fatal(err)
		}
		if got := downloads.Load(); got != 37 {
			t.Fatalf("execução %d: %d downloads", i+1, got)
		}
		b, err := os.ReadFile(filepath.Join(data, "CURRENT"))
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && current != string(b) {
			t.Fatal("repetição sem mudança trocou o banco ativo")
		}
		current = string(b)
	}
	raw := filepath.Join(archives, "contratos.json")
	payload := `{"numeroPagina":1,"totalPaginas":1,"totalRegistros":1,"data":[{"tipoPessoa":"PJ","niFornecedor":"00123456000149","numeroControlePNCP":"00000000000191-2-1/2026","dataPublicacaoPncp":"2026-07-15T12:00:00","orgaoEntidade":{"cnpj":"00000000000191"}}]}`
	if err := os.WriteFile(raw, []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(archives, "pncp.jsonl")
	run("complementos", "-fonte", "pncp", "-input", raw, "-out", out, "-competencia", "2026-07-15")
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := screening.Import(t.Context(), data, f); err != nil {
		t.Fatal(err)
	}
	h := handler(data, "")
	request(t, h, "/v1/cnpj/"+demo.Alpha, "", "", 200)
	for id, want := range map[string]string{demo.Head: "com_ocorrencias", "00000000000191": "sem_ocorrencias_na_carga"} {
		report := request(t, h, "/v1/cnpj/"+id+"/dossie", "", "", 200)
		found := false
		for _, row := range report["fontes"].([]any) {
			source := row.(map[string]any)
			if source["fonte"] == "pncp" && source["status"] == want && source["cobertura"] == "parcial" {
				found = true
			}
		}
		if !found {
			t.Fatal("vínculo do fornecedor divergente", report)
		}
	}
}
