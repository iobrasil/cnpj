package lookup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/iobrasil/cnpj/internal/registry"
)

const (
	headOffice = "00000000000191"
	branch     = "00000000000272"
	alpha      = "12ABC34501DE35"
	absent     = "00000000000353"
)

func publish(t *testing.T, dir, period, name string) {
	t.Helper()
	meta := registry.Metadata{Source: "https://example.org/" + period, Period: period}
	err := registry.Publish(t.Context(), dir, meta, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO companies(root, name, nature, size, capital)
			VALUES('00000000', ?, '2062', '03', '1200,00')`, name); err != nil {
			return err
		}
		_, err := tx.Exec(`
INSERT INTO companies(root, name) VALUES('12ABC345', 'Exemplo Alfa');
INSERT INTO establishments(cnpj, root, kind, trade_name, status, status_date, reason, opened, cnae, uf, city)
VALUES ('00000000000191', '00000000', '1', 'Sede', '02', '2020-01-02', '00', '2019-01-02', '6201501', 'SP', '7107'),
       ('00000000000272', '00000000', '2', 'Loja', '08', '2026-06-01', '01', '2021-01-02', '6204000', 'RJ', '6001');
INSERT INTO establishments(cnpj, root, kind, status, cnae, city, foreign_city, country)
VALUES ('12ABC34501DE35', '12ABC345', '1', '99', '0000001', '0001', 'Cidade externa', '063');
INSERT INTO secondary_cnaes(cnpj, cnae) VALUES('00000000000191', '6204000'), ('00000000000191', '0111301');
INSERT INTO domains(kind, code, label) VALUES
('municipios', '7107', 'São Paulo'), ('municipios', '6001', 'Rio de Janeiro'),
('cnaes', '6201501', 'Desenvolvimento de programas sob encomenda'),
('cnaes', '6204000', 'Consultoria em tecnologia da informação'),
('naturezas', '2062', 'Sociedade empresária limitada'), ('motivos', '01', 'Extinção'),
('qualificacoes', '22', 'Sócio'), ('paises', '063', 'Argentina');
INSERT INTO simples(root, opted, since, mei, mei_until)
VALUES ('00000000', 'S', '2020-02-01', 'N', '2023-12-31');
INSERT INTO partners(root, kind, name, document, qualification, joined, age_band)
VALUES ('00000000', '1', 'Exemplo Alfa', '12.ABC.345/01DE-35', '22', '2021-01-01', ''),
       ('00000000', '2', 'NOME_OCULTO', '***000001**', '22', '2022-01-01', 'FAIXA_OCULTA'),
       ('00000000', '3', 'NOME_OCULTO', '', '99', '', '');`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func openSnapshot(t *testing.T, dir string) *registry.Snapshot {
	t.Helper()
	snap, err := registry.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { snap.Close() })
	return snap
}

func TestGetEstablishmentAndCompany(t *testing.T) {
	dir := t.TempDir()
	publish(t, dir, "2026-07", "Exemplo Ltda")
	snap := openSnapshot(t, dir)
	snap.DB.SetMaxOpenConns(1)
	h, err := Get(t.Context(), snap, "00.000.000/0001-91")
	if err != nil {
		t.Fatal(err)
	}
	if h.CNPJ != headOffice || h.Kind != "1" || h.KindDescription != "Matriz" ||
		h.Name != "Exemplo Ltda" || h.TradeName != "Sede" || h.Status != "02" || h.StatusDescription != "Ativa" ||
		h.StatusDate != "2020-01-02" || h.Opened != "2019-01-02" || h.City != "7107" ||
		h.CityDescription != "São Paulo" || h.UF != "SP" || h.CNAE != "6201501" ||
		h.CNAEDescription != "Desenvolvimento de programas sob encomenda" ||
		h.NatureDescription != "Sociedade empresária limitada" || h.SizeDescription != "Empresa de pequeno porte" ||
		h.Capital != "1200,00" {
		t.Fatalf("matriz: %+v", h)
	}
	want := []Activity{{"0111301", ""}, {"6204000", "Consultoria em tecnologia da informação"}}
	if !reflect.DeepEqual(h.SecondaryCNAEs, want) {
		t.Errorf("atividades: %+v", h.SecondaryCNAEs)
	}
	if s := h.Simples; s == nil || s.Opted == nil || !*s.Opted || s.MEI == nil || *s.MEI ||
		s.Since != "2020-02-01" || s.MEIUntil != "2023-12-31" {
		t.Errorf("regime: %+v", s)
	}
	if len(h.Partners) != 3 || h.Partners[0].Name != "Exemplo Alfa" || h.Partners[0].Document != "12.ABC.345/01DE-35" ||
		h.Partners[1].QualificationDescription != "Sócio" || h.Partners[1].Document != "***000001**" ||
		h.Partners[1].Name != "" || h.Partners[2].Name != "" {
		t.Errorf("sócios: %+v", h.Partners)
	}

	b, err := Get(t.Context(), snap, branch)
	if err != nil {
		t.Fatal(err)
	}
	if b.CNPJ != branch || b.KindDescription != "Filial" || b.TradeName != "Loja" ||
		b.CityDescription != "Rio de Janeiro" || b.UF != "RJ" || b.StatusDescription != "Baixada" ||
		b.ReasonDescription != "Extinção" || b.CNAE != "6204000" || len(b.SecondaryCNAEs) != 0 ||
		h.Name != b.Name || !reflect.DeepEqual(h.Partners, b.Partners) || !reflect.DeepEqual(h.Simples, b.Simples) {
		t.Fatalf("filial: %+v", b)
	}
}

func TestDisclosure(t *testing.T) {
	for _, tc := range []struct{ kind, input, want string }{
		{"2", "***.000.000-**", "***.000.000-**"},
		{"2", "***********", "***********"},
		{"2", "***.***.000-**", "***.***.000-**"},
		{"2", "00000000000", ""},
		{"2", "**0000000**", ""},
		{"2", "***000000**extra", ""},
		{"1", "00000000000", ""},
		{"3", "***000000**", ""},
		{"9", alpha, ""},
	} {
		p := Partner{Kind: tc.kind}
		p.setIdentity("NOME_OCULTO", tc.input)
		if p.Name != "" || p.Document != tc.want {
			t.Errorf("tipo %s: %+v", tc.kind, p)
		}
	}
	if option("") != nil || option("?") != nil {
		t.Error("opção desconhecida deve ser nula")
	}
}

func TestGetErrors(t *testing.T) {
	dir := t.TempDir()
	publish(t, dir, "2026-07", "Exemplo")
	snap := openSnapshot(t, dir)
	if _, err := Get(t.Context(), nil, "12ABC34501DE36"); !errors.Is(err, registry.ErrInvalid) {
		t.Errorf("DV inválido: %v", err)
	}
	if _, err := Get(t.Context(), nil, alpha); !errors.Is(err, registry.ErrUnavailable) {
		t.Errorf("sem base: %v", err)
	}
	if _, err := Get(t.Context(), snap, absent); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("estabelecimento ausente na mesma raiz: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Get(ctx, snap, alpha); !errors.Is(err, context.Canceled) || !errors.Is(err, registry.ErrUnavailable) {
		t.Errorf("cancelamento: %v", err)
	}
}

func request(t *testing.T, mux *http.ServeMux, raw string, status int) string {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/cnpj/"+url.PathEscape(raw), nil))
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		w.Header().Get("Cache-Control") != "no-store" || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("HTTP %d: %v %s", w.Code, w.Header(), w.Body)
	}
	return w.Body.String()
}

func TestHTTPErrors(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	Register(mux, dir)
	check := func(raw string, status int, code string) {
		t.Helper()
		body := request(t, mux, raw, status)
		var fields map[string]string
		if json.Unmarshal([]byte(body), &fields) != nil || fields["erro"] != code ||
			fields["mensagem"] == "" || strings.Contains(body, raw) || strings.Contains(body, "CURRENT") {
			t.Errorf("erro HTTP: %s", body)
		}
		if status == http.StatusNotFound {
			if fields["competencia"] != "2026-07" || fields["origem"] != "https://example.org/2026-07" {
				t.Errorf("ausência sem versão: %s", body)
			}
		} else if len(fields) != 2 {
			t.Errorf("metadados sem base aberta: %s", body)
		}
	}
	check("00000000000192", 400, "cnpj_invalido")
	check("' OR 1=1", 400, "cnpj_invalido")
	check(headOffice, 503, "fonte_indisponivel")
	publish(t, dir, "2026-07", "Exemplo")
	check(absent, 404, "nao_encontrado")
}

func TestHTTPAlphaAndMissingData(t *testing.T) {
	dir := t.TempDir()
	publish(t, dir, "2026-07", "Exemplo")
	mux := http.NewServeMux()
	Register(mux, dir)
	raw := request(t, mux, "12.abc.345/01de-35", 200)
	if raw != request(t, mux, alpha, 200) {
		t.Fatal("resposta diferente para o mesmo CNPJ")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"cnpj": `"12ABC34501DE35"`, "razao_social": `"Exemplo Alfa"`, "nome_fantasia": `""`,
		"situacao": `"99"`, "situacao_descricao": `""`, "tipo": `"1"`, "cnae_principal": `"0000001"`,
		"cnae_principal_descricao": `""`, "municipio": `"0001"`, "municipio_descricao": `""`, "uf": `""`,
		"cidade_exterior": `"Cidade externa"`, "pais_descricao": `"Argentina"`,
		"simples": "null", "socios": "[]", "cnaes_secundarios": "[]",
		"origem": `"https://example.org/2026-07"`, "competencia": `"2026-07"`,
	} {
		if string(fields[key]) != want {
			t.Errorf("%s: %s, esperado %s", key, fields[key], want)
		}
	}
}

func TestHTTPPeriodChange(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	Register(mux, dir)
	check := func(period, name string) {
		t.Helper()
		publish(t, dir, period, name)
		body := request(t, mux, headOffice, 200)
		var d Dossier
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			t.Fatal(err)
		}
		if d.Name != name || d.Period != period || d.Source != "https://example.org/"+period ||
			strings.Contains(body, "OCULT") || !strings.Contains(body, "***000001**") {
			t.Errorf("dossiê: %s", body)
		}
	}
	check("2026-07", "Anterior")
	previous := openSnapshot(t, dir)
	check("2026-08", "Atual")
	d, err := Get(t.Context(), previous, headOffice)
	if err != nil || d.Name != "Anterior" || d.Period != "2026-07" {
		t.Fatalf("leitor anterior: %+v, %v", d, err)
	}
}
