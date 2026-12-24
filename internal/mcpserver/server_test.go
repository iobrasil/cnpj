package mcpserver_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/iobrasil/cnpj/internal/mcpserver"
	"github.com/iobrasil/cnpj/internal/registry"
)

const source = "https://example.org/receita"

func publish(t *testing.T, dir, period string) {
	t.Helper()
	err := registry.Publish(t.Context(), dir, registry.Metadata{Source: source, Period: period}, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
INSERT INTO companies(root, name, name_key, size) VALUES
 ('12ABC345','Exemplo Alfa','EXEMPLO ALFA','01'), ('00000000','Exemplo Beta','EXEMPLO BETA','01');
INSERT INTO establishments(cnpj,root,kind,status,opened,cnae,uf,city) VALUES
 ('12ABC34501DE35','12ABC345','1','02','2024-02-01','6201501','SP','7107'),
 ('00000000000191','00000000','1','02','2024-03-01','6201501','SP','7107');
INSERT INTO secondary_cnaes(cnpj,cnae) VALUES ('12ABC34501DE35','6204000');
INSERT INTO domains(kind,code,label) VALUES
 ('cnaes','6201501','Desenvolvimento sob encomenda'), ('cnaes','6204000','Consultoria'),
 ('municipios','7107','São Paulo');
INSERT INTO partners(root,kind,name,document) VALUES ('12ABC345','1','Sócia de teste','00000000000191');`)
		return err
	})
	require.NoError(t, err)
}

type client struct {
	session *mcp.ClientSession
	schemas map[string]*jsonschema.Resolved
}

func connect(t *testing.T, dir string, tls bool) client {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpserver.New(dir))
	start := httptest.NewServer
	if tls {
		start = httptest.NewTLSServer
	}
	httpServer := start(mux)
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	sdk := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1.0.0"}, nil)
	session, err := sdk.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: httpServer.URL + "/mcp", HTTPClient: httpServer.Client(), MaxRetries: -1,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, session.Close()) })
	list, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, list.Tools, 2)
	c := client{session: session, schemas: map[string]*jsonschema.Resolved{}}
	for _, tool := range list.Tools {
		require.Contains(t, []string{"consultar_cnpj", "buscar_empresas"}, tool.Name)
		require.NotNil(t, tool.Annotations)
		require.True(t, tool.Annotations.ReadOnlyHint)
		require.Equal(t, false, *tool.Annotations.DestructiveHint)
		require.Equal(t, false, *tool.Annotations.OpenWorldHint)
		require.NotEmpty(t, tool.Description)
		data, err := json.Marshal(tool.OutputSchema)
		require.NoError(t, err)
		var schema jsonschema.Schema
		require.NoError(t, json.Unmarshal(data, &schema))
		resolved, err := schema.Resolve(nil)
		require.NoError(t, err)
		c.schemas[tool.Name] = resolved
	}
	require.Len(t, c.schemas, 2)
	return c
}

// Check the actual wire format against the schema received via tools/list.
func (c client) call(t *testing.T, name string, args map[string]any, code string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	res, err := c.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	require.Equal(t, code != "", res.IsError, "%v", res.Content)
	require.NoError(t, c.schemas[name].Validate(res.StructuredContent))
	require.Len(t, res.Content, 1)
	require.IsType(t, &mcp.TextContent{}, res.Content[0])
	data, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, string(data), res.Content[0].(*mcp.TextContent).Text)
	body := res.StructuredContent.(map[string]any)
	if code == "" {
		require.NotContains(t, body, "erro")
	} else {
		require.Equal(t, code, body["erro"])
		require.NotEmpty(t, body["mensagem"])
	}
	return body
}

func TestLookupHTTPS(t *testing.T) {
	dir := t.TempDir()
	publish(t, dir, "2026-07")
	c := connect(t, dir, true)
	body := c.call(t, "consultar_cnpj", map[string]any{"cnpj": "12.abc.345/01de-35"}, "")
	require.Equal(t, "12ABC34501DE35", body["cnpj"])
	require.Equal(t, "Exemplo Alfa", body["razao_social"])
	require.Equal(t, "02", body["situacao"])
	require.Equal(t, "Ativa", body["situacao_descricao"])
	require.Equal(t, "6201501", body["cnae_principal"])
	require.Equal(t, "Desenvolvimento sob encomenda", body["cnae_principal_descricao"])
	require.Equal(t, []any{map[string]any{"codigo": "6204000", "descricao": "Consultoria"}}, body["cnaes_secundarios"])
	require.Equal(t, "São Paulo", body["municipio_descricao"])
	require.Equal(t, "SP", body["uf"])
	require.Equal(t, source, body["origem"])
	require.Equal(t, "2026-07", body["competencia"])
	require.NotContains(t, body, "socios")
	missing := c.call(t, "consultar_cnpj", map[string]any{"cnpj": "00000000000272"}, "nao_encontrado")
	require.Equal(t, source, missing["origem"])
	require.Equal(t, "2026-07", missing["competencia"])
}

func TestSearchHTTP(t *testing.T) {
	dir := t.TempDir()
	publish(t, dir, "2026-07")
	c := connect(t, dir, false)
	args := map[string]any{
		"nome": "exemplo", "cnae": "6201501", "uf": "SP", "municipio": "7107", "situacao": "02",
		"porte": "01", "abertura_de": "2024-02-01", "abertura_ate": "2024-03-01", "limite": 1,
	}
	page := c.call(t, "buscar_empresas", args, "")
	require.Equal(t, source, page["origem"])
	require.Equal(t, "2026-07", page["competencia"])
	require.Len(t, page["itens"], 1)
	require.NotEmpty(t, page["proximo"])
	args["apos"] = page["proximo"]
	next := c.call(t, "buscar_empresas", args, "")
	require.Len(t, next["itens"], 1)
	require.NotEqual(t, page["itens"], next["itens"])
	require.Empty(t, next["proximo"])
	empty := c.call(t, "buscar_empresas", map[string]any{"uf": "SC"}, "")
	require.Equal(t, []any{}, empty["itens"])

	// A cursor must never mix snapshots or leak metadata to later requests.
	publish(t, dir, "2026-08")
	stale := c.call(t, "buscar_empresas", args, "filtros_invalidos")
	require.Equal(t, "2026-08", stale["competencia"])
	bad := c.call(t, "buscar_empresas", map[string]any{"uf": "ZZ"}, "filtros_invalidos")
	require.Empty(t, bad["competencia"])
	current := c.call(t, "consultar_cnpj", map[string]any{"cnpj": "00000000000191"}, "")
	require.Equal(t, "00000000000191", current["cnpj"])
	require.Equal(t, "2026-08", current["competencia"])
}

func TestValidationBeforeOpenHTTP(t *testing.T) {
	dir := t.TempDir()
	c := connect(t, dir, false)
	for _, args := range []map[string]any{
		{}, {"cnpj": 123}, {"cnpj": "12ABC34501DE36"}, {"cnpj": "00000000000191", "extra": true},
	} {
		c.call(t, "consultar_cnpj", args, "cnpj_invalido")
	}
	for _, args := range []map[string]any{
		{}, {"uf": "ZZ"}, {"uf": "SP", "limite": 0}, {"uf": "SP", "limite": 101}, {"uf": "SP", "apos": "inválido"},
		{"uf": "SP", "limite": "2"}, {"uf": "SP", "desconhecido": true}, {"abertura_de": "2026-02-30"},
	} {
		c.call(t, "buscar_empresas", args, "filtros_invalidos")
	}
	for name, args := range map[string]map[string]any{
		"consultar_cnpj": {"cnpj": "12ABC34501DE35"}, "buscar_empresas": {"uf": "SP"},
	} {
		body := c.call(t, name, args, "fonte_indisponivel")
		require.Empty(t, body["origem"])
		require.Empty(t, body["competencia"])
		require.NotContains(t, body["mensagem"], dir)
	}
}

func TestHTTPGuards(t *testing.T) {
	h := mcpserver.New(t.TempDir())
	for _, tc := range []struct {
		origin       string
		size, status int
	}{
		{"https://untrusted.example", 1, http.StatusForbidden},
		{"", 65537, http.StatusRequestEntityTooLarge},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", strings.NewReader(strings.Repeat(" ", tc.size)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, tc.status, w.Code)
	}
}
