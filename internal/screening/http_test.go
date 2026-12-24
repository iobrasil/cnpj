package screening

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/iobrasil/cnpj/internal/identifier"
	"github.com/iobrasil/cnpj/internal/registry"
)

const (
	mainID   = "00000000000191"
	branchID = "00000000000272"
	sample   = `{"cnpj":"00000000000191","referencia":"registro-123","situacao":"suspensa","descricao":"NÃO EXPOR","url":"https://example.org/123"}` + "\n"
	endpoint = "/v1/cnpj/" + mainID + "/dossie"
)

func header(source, coverage, period string) string {
	return fmt.Sprintf(`{"fonte":%q,"origem":"https://example.org/%s","competencia":%q,"coletado_em":"2026-08-01T00:00:00Z","cobertura":%q,"escopo":"Amostra PJ"}`, source, source, period, coverage) + "\n"
}

func seed(t *testing.T, dir string) {
	t.Helper()
	err := registry.Publish(t.Context(), dir, registry.Metadata{Source: "https://example.org/receita", Period: "2026-07"}, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO companies(root,name) VALUES('00000000','Exemplo PJ');
			INSERT INTO establishments(cnpj,root,status,kind) VALUES
				('00000000000191','00000000','02','1'),
				('00000000000272','00000000','02','2');
			INSERT INTO partners(root,kind,document) VALUES('00000000','2','***123456**')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func load(t *testing.T, dir, data string) {
	t.Helper()
	if err := Import(t.Context(), dir, strings.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}

func request(t *testing.T, dir, path, body string, status int) string {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, dir)
	method := http.MethodGet
	if path == "/v1/triagem" {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("HTTP %d %v %s", w.Code, w.Header(), w.Body)
	}
	return w.Body.String()
}

func decodeReport(t *testing.T, s string) report {
	t.Helper()
	var r report
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Sources) != 5 || !strings.Contains(r.Notice, "não comprova regularidade") {
		t.Fatal(s)
	}
	return r
}

func TestOnboarding(t *testing.T) {
	dir := t.TempDir()
	seed(t, dir)
	r := decodeReport(t, request(t, dir, endpoint, "", 200))
	if r.Registry.Status != "encontrado" || r.Registry.Name != "Exemplo PJ" || r.Registry.Period != "2026-07" || r.Registry.Situation != "02" {
		t.Fatal(r)
	}
	for _, s := range r.Sources {
		if s.Status != unavailable || s.Evidence != nil || s.Period != "" {
			t.Fatal(s)
		}
	}
	load(t, dir, header("ceis", "parcial", "2026-07-31")+sample)
	load(t, dir, header("cnep", "completa", "2026-07"))
	raw := request(t, dir, "/v1/cnpj/00.000.000%2F0001-91/dossie", "", 200)
	r = decodeReport(t, raw)
	got := r.Sources[0]
	if r.CNPJ != mainID || got.Source != "ceis" || got.Status != "com_ocorrencias" || got.Coverage != "parcial" ||
		got.Scope != "Amostra PJ" || got.Origin != "https://example.org/ceis" || got.Period != "2026-07-31" ||
		got.Collected != "2026-08-01T00:00:00Z" || len(got.Evidence) != 1 ||
		got.Evidence[0] != (evidence{mainID, "registro-123", "suspensa", "https://example.org/123"}) {
		t.Fatal(raw)
	}
	if s := r.Sources[1]; s.Status != "sem_ocorrencias_na_carga" || s.Evidence == nil || len(s.Evidence) != 0 {
		t.Fatal(s)
	}
	for _, word := range []string{"***123456**", "socios", "NÃO EXPOR", "aprovado", "regular\":", "risco", "certificado"} {
		if strings.Contains(raw, word) {
			t.Errorf("campo inesperado %q", word)
		}
	}
}

func TestSuppliers(t *testing.T) {
	dir := t.TempDir()
	seed(t, dir)
	load(t, dir, header("pgfn_fgts", "parcial", "2026-Q2")+sample)
	load(t, dir, header("pgfn_uniao", "completa", "2026-Q1"))
	load(t, dir, header("pncp", "parcial", "2026-07-31")+strings.Replace(sample, mainID, "12ABC34501DE35", 1))
	raw := request(t, dir, "/v1/triagem", `{"cnpjs":["00000000000272","00.000.000/0001-91","12abc34501de35"]}`, 200)
	var batch struct {
		Items []report `json:"itens"`
	}
	if err := json.Unmarshal([]byte(raw), &batch); err != nil || len(batch.Items) != 3 {
		t.Fatal(raw)
	}
	branch, main, unknown := batch.Items[0], batch.Items[1], batch.Items[2]
	if branch.CNPJ != branchID || branch.Registry.Kind != "2" || branch.Sources[3].Status != "sem_ocorrencias_na_carga" ||
		branch.Sources[3].Coverage != "parcial" || len(branch.Sources[3].Evidence) != 0 ||
		main.CNPJ != mainID || main.Registry.Kind != "1" || main.Sources[3].Status != "com_ocorrencias" ||
		main.Sources[3].Period != "2026-Q2" || main.Sources[2].Period != "2026-Q1" ||
		unknown.Registry.Status != "nao_encontrado" || unknown.Sources[4].Status != "com_ocorrencias" ||
		unknown.CNPJ != "12ABC34501DE35" {
		t.Fatal(raw)
	}
	for _, item := range batch.Items {
		if item.Notice != notice {
			t.Fatal(item)
		}
	}
}

func TestLimitsBeforeOpening(t *testing.T) {
	dir := t.TempDir()
	request(t, dir, "/v1/cnpj/00000000/dossie", "", 400)
	for _, body := range []string{"", "null", "{}", `{"cnpjs":[]}`, `{"cnpjs":[1]}`, `{"cnpjs":["00000000000191","invalido"]}`,
		`{"cnpjs":["00000000000191","00.000.000/0001-91"]}`, `{"cnpjs":["00000000000191"],"nome":"x"}`,
		`{"cnpjs":[],"cnpjs":["00000000000191"]}`, `{"cnpjs":["00000000000191"]}{}`} {
		request(t, dir, "/v1/triagem", body, 400)
	}
	request(t, dir, "/v1/triagem", strings.Repeat(" ", maxBody+1), 413)
	ids := []string{}
	for i := 1; len(ids) <= maxBatch; i++ {
		id := fmt.Sprintf("%014d", i)
		if _, err := identifier.Normalize(id); err == nil {
			ids = append(ids, id)
		}
		if i > 10000 {
			t.Fatal("falha ao gerar CNPJs")
		}
	}
	for _, size := range []int{maxBatch, maxBatch + 1} {
		body, _ := json.Marshal(map[string][]string{"cnpjs": ids[:size]})
		if _, ok := parseBatch(body); ok != (size == maxBatch) {
			t.Fatalf("limite %d", size)
		}
	}
	request(t, dir, endpoint, "", 503)
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("consulta criou arquivos: %v %v", files, err)
	}
}
