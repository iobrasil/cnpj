package lookup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/iobrasil/cnpj/internal/identifier"
	"github.com/iobrasil/cnpj/internal/registry"
)

// Get validates the full CNPJ. The caller owns the snapshot and must close it.
func Get(ctx context.Context, snap *registry.Snapshot, raw string) (Dossier, error) {
	cnpj, err := identifier.Normalize(raw)
	if err != nil {
		return Dossier{}, registry.ErrInvalid
	}
	return getNormalized(ctx, snap, cnpj)
}

const establishmentSQL = `
SELECT e.cnpj, e.root, c.name, e.trade_name, e.kind, e.opened,
       e.status, e.status_date, e.reason, COALESCE(r.label, ''),
       e.special_status, e.special_date, e.cnae, COALESCE(a.label, ''),
       e.city, COALESCE(m.label, ''), e.uf, e.foreign_city,
       e.country, COALESCE(p.label, ''), c.nature, COALESCE(n.label, ''),
       c.size, c.capital
FROM establishments e
LEFT JOIN companies c ON c.root = e.root
LEFT JOIN domains r ON r.kind = 'motivos' AND r.code = e.reason
LEFT JOIN domains a ON a.kind = 'cnaes' AND a.code = e.cnae
LEFT JOIN domains m ON m.kind = 'municipios' AND m.code = e.city
LEFT JOIN domains p ON p.kind = 'paises' AND p.code = e.country
LEFT JOIN domains n ON n.kind = 'naturezas' AND n.code = c.nature
WHERE e.cnpj = ?`

func getNormalized(ctx context.Context, snap *registry.Snapshot, cnpj string) (Dossier, error) {
	if snap == nil || snap.DB == nil {
		return Dossier{}, registry.ErrUnavailable
	}
	d := Dossier{Source: snap.Meta.Source, Period: snap.Meta.Period}
	var root string
	// An absent company leaves NULL in required columns and fails Scan.
	// Only a missing establishment should produce ErrNotFound.
	err := snap.DB.QueryRowContext(ctx, establishmentSQL, cnpj).Scan(
		&d.CNPJ, &root, &d.Name, &d.TradeName, &d.Kind, &d.Opened,
		&d.Status, &d.StatusDate, &d.Reason, &d.ReasonDescription,
		&d.SpecialStatus, &d.SpecialDate, &d.CNAE, &d.CNAEDescription,
		&d.City, &d.CityDescription, &d.UF, &d.ForeignCity,
		&d.Country, &d.CountryDescription, &d.Nature, &d.NatureDescription,
		&d.Size, &d.Capital,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Dossier{}, registry.ErrNotFound
	}
	if err != nil {
		return Dossier{}, fmt.Errorf("%w: estabelecimento: %w", registry.ErrUnavailable, err)
	}
	d.KindDescription = kinds[d.Kind]
	d.StatusDescription = statuses[d.Status]
	d.SizeDescription = sizes[d.Size]

	// Separate queries avoid multiplying partners by secondary activities.
	if d.SecondaryCNAEs, err = activities(ctx, snap.DB, cnpj); err != nil {
		return Dossier{}, fmt.Errorf("%w: atividades: %w", registry.ErrUnavailable, err)
	}
	if d.Simples, err = simples(ctx, snap.DB, root); err != nil {
		return Dossier{}, fmt.Errorf("%w: simples: %w", registry.ErrUnavailable, err)
	}
	if d.Partners, err = partners(ctx, snap.DB, root); err != nil {
		return Dossier{}, fmt.Errorf("%w: sócios: %w", registry.ErrUnavailable, err)
	}
	return d, nil
}

func activities(ctx context.Context, db *sql.DB, cnpj string) ([]Activity, error) {
	rows, err := db.QueryContext(ctx, `
SELECT s.cnae, COALESCE(d.label, '')
FROM secondary_cnaes s
LEFT JOIN domains d ON d.kind = 'cnaes' AND d.code = s.cnae
WHERE s.cnpj = ? ORDER BY s.cnae`, cnpj)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Activity{}
	for rows.Next() {
		var a Activity
		if err := rows.Scan(&a.Code, &a.Description); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

func simples(ctx context.Context, db *sql.DB, root string) (*Simples, error) {
	var s Simples
	var opted, mei string
	err := db.QueryRowContext(ctx, `
SELECT opted, since, until_date, mei, mei_since, mei_until
FROM simples WHERE root = ?`, root).Scan(
		&opted, &s.Since, &s.Until, &mei, &s.MEISince, &s.MEIUntil,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.Opted, s.MEI = option(opted), option(mei)
	return &s, nil
}

func partners(ctx context.Context, db *sql.DB, root string) ([]Partner, error) {
	rows, err := db.QueryContext(ctx, `
SELECT p.kind, CASE WHEN p.kind = '1' THEN p.name ELSE '' END,
       p.document, p.qualification, COALESCE(d.label, ''), p.joined
FROM partners p
LEFT JOIN domains d ON d.kind = 'qualificacoes' AND d.code = p.qualification
WHERE p.root = ?
ORDER BY p.kind, p.qualification, p.joined, p.document, p.name`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Partner{}
	for rows.Next() {
		var p Partner
		var name, document string
		if err := rows.Scan(&p.Kind, &name, &document, &p.Qualification, &p.QualificationDescription, &p.Joined); err != nil {
			return nil, err
		}
		p.KindDescription = partnerKinds[p.Kind]
		p.setIdentity(name, document)
		result = append(result, p)
	}
	return result, rows.Err()
}
