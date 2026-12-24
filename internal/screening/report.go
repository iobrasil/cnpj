package screening

import (
	"context"
	"database/sql"
	"errors"

	"github.com/iobrasil/cnpj/internal/lookup"
	"github.com/iobrasil/cnpj/internal/registry"
)

const (
	maxEvidence = 10
	notice      = "Resultados limitados às competências e aos escopos informados. A ausência de ocorrências não comprova regularidade. Esta consulta não substitui certidões."
)

type result struct {
	metadata
	Status    string     `json:"status"`
	Evidence  []evidence `json:"ocorrencias"`
	Truncated bool       `json:"truncado"`
}

type registration struct {
	registry.Metadata
	Status    string `json:"status"`
	Name      string `json:"razao_social,omitempty"`
	TradeName string `json:"nome_fantasia,omitempty"`
	Kind      string `json:"tipo,omitempty"`
	Situation string `json:"situacao,omitempty"`
	Activity  string `json:"cnae_principal,omitempty"`
	City      string `json:"municipio,omitempty"`
	UF        string `json:"uf,omitempty"`
}

type report struct {
	CNPJ     string       `json:"cnpj"`
	Registry registration `json:"receita"`
	Sources  []result     `json:"fontes"`
	Notice   string       `json:"aviso"`
}

func readRegistry(ctx context.Context, snap *registry.Snapshot, cnpj string) registration {
	r := registration{Status: unavailable}
	if snap == nil {
		return r
	}
	r.Metadata = snap.Meta
	d, err := lookup.Get(ctx, snap, cnpj)
	switch {
	case errors.Is(err, registry.ErrNotFound):
		r.Status = "nao_encontrado"
	case err == nil:
		// Exclude partners and their identifiers from batch reports.
		r.Status = "encontrado"
		r.Name, r.TradeName, r.Kind = d.Name, d.TradeName, d.Kind
		r.Situation, r.Activity, r.City, r.UF = d.Status, d.CNAE, d.City, d.UF
	}
	return r
}

func readLoads(ctx context.Context, tx *sql.Tx) (map[string]metadata, error) {
	// An explicit outage takes precedence over the previous successful load.
	rows, err := tx.QueryContext(ctx, `SELECT source,origin,period,collected,coverage,scope
		FROM loads ORDER BY failed`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	loads := make(map[string]metadata)
	for rows.Next() {
		var m metadata
		if err := rows.Scan(&m.Source, &m.Origin, &m.Period, &m.Collected, &m.Coverage, &m.Scope); err != nil {
			return nil, err
		}
		loads[m.Source] = m
	}
	return loads, rows.Err()
}

func readEvidence(ctx context.Context, tx *sql.Tx, m metadata, cnpj string) result {
	r := result{metadata: m, Status: unavailable}
	if m.Coverage == unavailable {
		return r
	}
	rows, err := tx.QueryContext(ctx, `SELECT cnpj,reference,status,url FROM occurrences
		WHERE source=? AND cnpj=? ORDER BY reference,status,url LIMIT ?`, m.Source, cnpj, maxEvidence+1)
	if err != nil {
		return r
	}
	defer rows.Close()
	items := []evidence{}
	for rows.Next() {
		var e evidence
		if err := rows.Scan(&e.CNPJ, &e.Reference, &e.Status, &e.URL); err != nil {
			return r
		}
		items = append(items, e)
	}
	if rows.Err() != nil {
		return r
	}
	r.Status = "sem_ocorrencias_na_carga"
	if len(items) > 0 {
		r.Status = "com_ocorrencias"
	}
	r.Truncated = len(items) > maxEvidence
	r.Evidence = items[:min(len(items), maxEvidence)]
	return r
}

// Each request pins one Receita snapshot and one complementary read transaction.
// Missing stores are independent, so a healthy source can still answer.
func screen(ctx context.Context, dir string, ids []string) ([]report, bool) {
	snap, err := registry.Open(ctx, dir)
	if err == nil {
		defer snap.Close()
	}
	var tx *sql.Tx
	var loads map[string]metadata
	if db, err := openStore(dir, true); err == nil {
		defer db.Close()
		if tx, err = db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}); err == nil {
			defer tx.Rollback()
			// A partial read may have missed an outage marker. Fail closed.
			if loads, err = readLoads(ctx, tx); err != nil {
				loads = nil
			}
		}
	}

	items := make([]report, 0, len(ids))
	available := false
	for _, cnpj := range ids {
		r := report{CNPJ: cnpj, Registry: readRegistry(ctx, snap, cnpj), Notice: notice}
		available = available || r.Registry.Status != unavailable
		for _, source := range sources {
			m, ok := loads[source]
			if !ok {
				m = metadata{Source: source, Coverage: unavailable}
			}
			res := readEvidence(ctx, tx, m, cnpj)
			available = available || res.Status != unavailable
			r.Sources = append(r.Sources, res)
		}
		items = append(items, r)
	}
	return items, available
}
