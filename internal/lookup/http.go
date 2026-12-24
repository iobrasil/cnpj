package lookup

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/iobrasil/cnpj/internal/identifier"
	"github.com/iobrasil/cnpj/internal/registry"
)

// Register opens the current snapshot per request so a new publication
// takes effect without restarting the server.
func Register(mux *http.ServeMux, dir string) {
	mux.HandleFunc("GET /v1/cnpj/{cnpj}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		cnpj, err := identifier.Normalize(r.PathValue("cnpj"))
		if err != nil {
			writeError(w, registry.ErrInvalid, registry.Metadata{})
			return
		}
		snap, err := registry.Open(r.Context(), dir)
		if err != nil {
			writeError(w, registry.ErrUnavailable, registry.Metadata{})
			return
		}
		defer snap.Close()
		d, err := getNormalized(r.Context(), snap, cnpj)
		if err != nil {
			writeError(w, err, snap.Meta)
			return
		}
		_ = json.NewEncoder(w).Encode(d)
	})
}

func writeError(w http.ResponseWriter, err error, meta registry.Metadata) {
	status := http.StatusServiceUnavailable
	code, message := "fonte_indisponivel", "A base cadastral está indisponível."
	switch {
	case errors.Is(err, registry.ErrInvalid):
		status = http.StatusBadRequest
		code, message = "cnpj_invalido", "Informe um CNPJ válido com 14 caracteres e dois dígitos verificadores numéricos."
	case errors.Is(err, registry.ErrNotFound):
		status = http.StatusNotFound
		code, message = "nao_encontrado", "CNPJ não encontrado na competência consultada."
	}
	result := map[string]string{"erro": code, "mensagem": message}
	if meta.Period != "" {
		result["origem"], result["competencia"] = meta.Source, meta.Period
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
