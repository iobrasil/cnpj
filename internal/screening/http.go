package screening

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/iobrasil/cnpj/internal/identifier"
)

const (
	maxBatch = 20
	maxBody  = 4096
)

// Register adds read-only screening endpoints. No remote requests are made.
func Register(mux *http.ServeMux, dir string) {
	mux.HandleFunc("GET /v1/cnpj/{cnpj}/dossie", func(w http.ResponseWriter, r *http.Request) {
		cnpj, err := identifier.Normalize(r.PathValue("cnpj"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "cnpj_invalido", "mensagem": "Informe um CNPJ válido."})
			return
		}
		respond(w, r, dir, []string{cnpj}, false)
	})
	mux.HandleFunc("POST /v1/triagem", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"erro": "corpo_invalido", "mensagem": "Envie um corpo JSON de até 4096 bytes."})
			return
		}
		ids, ok := parseBatch(body)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"erro": "lote_invalido", "mensagem": "Envie apenas cnpjs com 1 a 20 CNPJs válidos e distintos."})
			return
		}
		respond(w, r, dir, ids, true)
	})
}

func parseBatch(body []byte) ([]string, bool) {
	d := json.NewDecoder(bytes.NewReader(body))
	// Require exactly one field, including when a key is repeated.
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return nil, false
	}
	key, err := d.Token()
	var ids []string
	if err != nil || key != "cnpjs" || d.Decode(&ids) != nil || len(ids) == 0 || len(ids) > maxBatch {
		return nil, false
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return nil, false
	}
	seen := make(map[string]bool, len(ids))
	for i, raw := range ids {
		id, err := identifier.Normalize(raw)
		if err != nil || seen[id] {
			return nil, false
		}
		seen[id] = true
		ids[i] = id
	}
	return ids, true
}

func respond(w http.ResponseWriter, r *http.Request, dir string, ids []string, batch bool) {
	items, available := screen(r.Context(), dir, ids)
	switch {
	case !available:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"erro": "fonte_indisponivel", "mensagem": "Nenhuma fonte disponível para a consulta.", "itens": items,
		})
	case batch:
		writeJSON(w, http.StatusOK, map[string]any{"itens": items})
	default:
		writeJSON(w, http.StatusOK, items[0])
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
