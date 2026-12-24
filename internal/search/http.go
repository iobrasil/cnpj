package search

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/iobrasil/cnpj/internal/registry"
)

func parseFilters(raw string) (Filters, error) {
	if len(raw) > 8192 {
		return Filters{}, invalid("consulta muito longa")
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return Filters{}, invalid("consulta malformada")
	}
	var f Filters
	fields := map[string]*string{
		"nome": &f.Name, "cnae": &f.CNAE, "uf": &f.UF, "municipio": &f.City,
		"situacao": &f.Status, "porte": &f.Size, "abertura_de": &f.OpenedFrom,
		"abertura_ate": &f.OpenedTo, "apos": &f.After,
	}
	for key, entries := range values {
		if len(entries) != 1 || entries[0] == "" {
			return Filters{}, invalid("parâmetro vazio ou repetido")
		}
		if key == "limite" {
			n, err := strconv.ParseUint(entries[0], 10, 8)
			if err != nil || n == 0 || n > maxLimit {
				return Filters{}, invalid("limite deve estar entre 1 e 100")
			}
			f.Limit = int(n)
			continue
		}
		field := fields[key]
		if field == nil {
			return Filters{}, invalid("parâmetro desconhecido")
		}
		*field = entries[0]
	}
	return f, Validate(f)
}

func Register(mux *http.ServeMux, dir string) {
	mux.HandleFunc("GET /v1/empresas", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		f, err := parseFilters(r.URL.RawQuery)
		if err != nil {
			writeError(w, err)
			return
		}
		snap, err := registry.Open(r.Context(), dir)
		if err != nil {
			writeError(w, err)
			return
		}
		defer snap.Close()
		result, err := Find(r.Context(), snap, f)
		if err != nil {
			writeError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	})
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	code, message := "fonte_indisponivel", "Base indisponível ou tempo de consulta excedido."
	if errors.Is(err, registry.ErrInvalid) {
		status, code, message = http.StatusBadRequest, "filtros_invalidos", err.Error()
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"erro": code, "mensagem": message})
}
