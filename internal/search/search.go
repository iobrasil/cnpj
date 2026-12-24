package search

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/iobrasil/cnpj/internal/registry"
)

const queryTimeout = 3 * time.Second

type Item struct {
	CNPJ      string `json:"cnpj"`
	Name      string `json:"razao_social"`
	TradeName string `json:"nome_fantasia"`
	Kind      string `json:"tipo"`
	Status    string `json:"situacao"`
	Size      string `json:"porte"`
	Opened    string `json:"data_abertura"`
	CNAE      string `json:"cnae_principal"`
	CNAEMatch string `json:"cnae_correspondencia,omitempty"`
	UF        string `json:"uf"`
	City      string `json:"municipio"`
}

type Result struct {
	Items  []Item `json:"itens"`
	Next   string `json:"proximo"`
	Source string `json:"origem"`
	Period string `json:"competencia"`
}

// Find reads one bounded page, including one lookahead row only when
// available. It never counts all matches or skips rows with OFFSET.
func Find(ctx context.Context, snap *registry.Snapshot, f Filters) (Result, error) {
	f, pos, err := prepare(f)
	if err != nil {
		return Result{}, err
	}
	if snap == nil || snap.DB == nil {
		return Result{}, registry.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	// Use the immutable file already open, never re-read CURRENT. A reload
	// of the same period also gets a new filename.
	var file string
	if err := snap.DB.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&file); err != nil {
		return Result{}, unavailable(err)
	}
	version := digest([]byte(filepath.Base(file) + "\x00" + snap.Meta.Source + "\x00" + snap.Meta.Period))
	if pos.CNPJ != "" && pos.Version != version {
		return Result{}, invalid("a base mudou, reinicie a busca sem apos")
	}
	sql, args := query(f, pos)
	rows, err := snap.DB.QueryContext(ctx, sql, args...)
	if err != nil {
		return Result{}, unavailable(err)
	}
	defer rows.Close()
	result := Result{Items: make([]Item, 0, f.Limit), Source: snap.Meta.Source, Period: snap.Meta.Period}
	for rows.Next() {
		if len(result.Items) == f.Limit {
			pos.Filters, pos.Version = f.fingerprint(), version
			result.Next = pos.encode()
			break
		}
		var item Item
		if err := rows.Scan(&pos.Key, &item.CNPJ, &item.Name, &item.TradeName, &item.Kind,
			&item.Status, &item.Size, &item.Opened, &item.CNAE, &item.UF, &item.City); err != nil {
			return Result{}, unavailable(err)
		}
		pos.CNPJ = item.CNPJ
		if f.CNAE != "" {
			item.CNAEMatch = "principal"
			if f.CNAE != item.CNAE {
				item.CNAEMatch = "secundario"
			}
		}
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return Result{}, unavailable(err)
	}
	return result, nil
}

func unavailable(err error) error {
	return fmt.Errorf("%w: %w", registry.ErrUnavailable, err)
}
