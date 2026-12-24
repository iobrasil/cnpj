// Package importer builds one immutable Receita snapshot from a local manifest.
package importer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/iobrasil/cnpj/internal/identifier"
	"github.com/iobrasil/cnpj/internal/registry"
	"github.com/iobrasil/cnpj/parser"
)

// Run verifies and imports every part of a single competence. Only Publish can
// make the candidate live, after the callback and all integrity checks succeed.
func Run(ctx context.Context, manifestPath, dataDir string) error {
	m, err := readManifest(manifestPath)
	if err != nil {
		return err
	}
	base := filepath.Dir(manifestPath)
	// Both the live manifest and the historical copy use paths relative
	// to the download root. Scope os.Root to the month for the latter.
	if filepath.Base(manifestPath) == "manifesto.json" && filepath.Base(base) == m.Period {
		for i := range m.Files {
			m.Files[i].Path = strings.TrimPrefix(m.Files[i].Path, m.Period+"/")
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	digest, err := m.fingerprint()
	if err != nil {
		return err
	}
	if sameInventory(ctx, dataDir, digest) {
		// Still check the actual archives. A corrupted local ZIP must not be
		// reported as a successful re-run just because the manifest matches.
		for _, part := range m.Files {
			f, err := root.Open(filepath.FromSlash(part.Path))
			if err != nil {
				return err
			}
			err = part.verify(ctx, f)
			f.Close()
			if err != nil {
				return fmt.Errorf("%s: %w", part.Kind, err)
			}
		}
		log.Printf("competência=%s já publicada, %d arquivos reconferidos", m.Period, len(m.Files))
		return ctx.Err()
	}
	err = registry.Publish(ctx, dataDir, m.Metadata, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE imported_inventory (digest TEXT NOT NULL)"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO imported_inventory VALUES(?)", digest); err != nil {
			return err
		}
		for i, part := range m.Files {
			if err := load(ctx, tx, root, part); err != nil {
				return fmt.Errorf("%s (parte %d): %w", part.Kind, i+1, err)
			}
		}
		return nil
	})
	if err == nil {
		log.Printf("competência=%s publicada arquivos=%d", m.Period, len(m.Files))
	}
	return err
}

// Ignore collection timestamps and storage paths. Bump the format version
// when changing the imported projection, even if the source CSV is unchanged.
func (m manifest) fingerprint() (string, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	if err := enc.Encode([]string{"cnpj-v1", m.Source, m.Period}); err != nil {
		return "", err
	}
	for _, f := range m.Files {
		f.Path = ""
		f.SHA256 = strings.ToLower(f.SHA256)
		if err := enc.Encode(f); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func sameInventory(ctx context.Context, dir, digest string) bool {
	active, err := registry.Open(ctx, dir)
	if err != nil {
		return false
	}
	defer active.Close()
	var previous string
	return active.DB.QueryRowContext(ctx, "SELECT digest FROM imported_inventory").Scan(&previous) == nil && digest == previous
}

var inserts = map[string]string{
	"empresas": `INSERT INTO companies(root,name,name_key,nature,qualification,capital,size,entity) VALUES(?,?,?,?,?,?,?,?)`,
	"estabelecimentos": `INSERT INTO establishments(cnpj,root,kind,trade_name,trade_key,status,status_date,reason,foreign_city,country,opened,cnae,uf,city,special_status,special_date)
      SELECT ?,root,?,
        CASE WHEN nature IN ('4120','4138','4146') THEN '' ELSE ? END,
        CASE WHEN nature IN ('4120','4138','4146') THEN '' ELSE ? END,
        ?,?,?,?,?,?,?,?,?,?,? FROM companies WHERE root=?`,
	"socios": `INSERT INTO partners(root,kind,name,document,qualification,joined,country,age_band)
        VALUES(?,?,CASE WHEN EXISTS(SELECT 1 FROM companies WHERE root=? AND nature IN ('4120','4138','4146'))
          THEN '' ELSE ? END,?,?,?,?,?)`,
	"simples": `INSERT INTO simples(root,opted,since,until_date,mei,mei_since,mei_until) VALUES(?,?,?,?,?,?,?)`,
}

type loader struct {
	ctx                          context.Context
	kind                         string
	insert, secondary            *sql.Stmt
	rows, omitted, secondaryRows int64
}

func load(ctx context.Context, tx *sql.Tx, root *os.Root, part archive) error {
	query := inserts[part.Kind]
	if query == "" {
		query = "INSERT INTO domains(kind,code,label) VALUES(?,?,?)"
	}
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	l := loader{ctx: ctx, kind: part.Kind, insert: stmt}
	if part.Kind == "estabelecimentos" {
		l.secondary, err = tx.PrepareContext(ctx, "INSERT INTO secondary_cnaes(cnpj,cnae) VALUES(?,?) ON CONFLICT(cnpj,cnae) DO NOTHING")
		if err != nil {
			return err
		}
		defer l.secondary.Close()
	}
	err = part.read(ctx, root, func(row any) error {
		if err := l.store(row); err != nil {
			return err
		}
		l.rows++
		if l.rows%1000000 == 0 {
			log.Printf("tipo=%s em processamento registros=%d", part.Kind, l.rows)
		}
		return nil
	})
	if err == nil && l.rows == 0 {
		err = errors.New("arquivo sem registros")
	}
	log.Printf("tipo=%s registros=%d secundários=%d documentos_omitidos=%d concluído=%t", part.Kind, l.rows, l.secondaryRows, l.omitted, err == nil)
	return err
}

func (l *loader) exec(values ...any) error {
	_, err := l.insert.ExecContext(l.ctx, values...)
	return err
}

func (l *loader) store(row any) error {
	switch r := row.(type) {
	case *parser.EnterpriseData:
		root, err := identifier.Root(r.BasicCNPJ)
		if err != nil {
			return err
		}
		name := r.CorporateName
		switch r.LegalNature {
		case "4120", "4138", "4146":
			name = ""
		case "2135":
			name = publicName(name)
		}
		return l.exec(root, name, registry.Fold(name), r.LegalNature, r.ResponsibleQualification, r.SocialCapital, r.CompanySize, r.FederativeEntity)
	case *parser.EstablishmentData:
		return l.establishment(r)
	case *parser.PartnerData:
		root, err := identifier.Root(r.Root)
		if err != nil {
			return err
		}
		if r.Kind != "1" && r.Kind != "2" && r.Kind != "3" {
			return errors.New("tipo de sócio inválido")
		}
		if err := dates(&r.Joined); err != nil {
			return err
		}
		var name, doc string
		if r.Kind == "1" {
			doc, err = identifier.Normalize(r.Document)
			if err == nil {
				name = publicName(r.Name)
			}
		} else if masked.MatchString(r.Document) {
			doc = r.Document
		}
		if r.Document != "" && doc == "" {
			l.omitted++
		}
		partnerRoot := ""
		if doc != "" && r.Kind == "1" {
			partnerRoot = doc[:8]
		}
		return l.exec(root, r.Kind, partnerRoot, name, doc, r.Qualification, r.Joined, r.Country, r.AgeBand)
	case *parser.SimplesData:
		root, err := identifier.Root(r.Root)
		if err != nil {
			return err
		}
		if !option(r.Opted) || !option(r.MEI) {
			return errors.New("opção Simples/MEI inválida")
		}
		if err := dates(&r.Since, &r.Until, &r.MEISince, &r.MEIUntil); err != nil {
			return err
		}
		return l.exec(root, r.Opted, r.Since, r.Until, r.MEI, r.MEISince, r.MEIUntil)
	case *parser.DomainData:
		if r.Code == "" || r.Label == "" {
			return errors.New("domínio sem código ou descrição")
		}
		return l.exec(l.kind, r.Code, r.Label)
	default:
		return errors.New("registro desconhecido")
	}
}

func (l *loader) establishment(r *parser.EstablishmentData) error {
	if len(r.CNPJBasico) != 8 || len(r.CNPJOrdem) != 4 || len(r.CNPJDV) != 2 {
		return errors.New("partes do CNPJ inválidas")
	}
	cnpj, err := identifier.Normalize(r.CNPJBasico + r.CNPJOrdem + r.CNPJDV)
	if err != nil {
		return err
	}
	if r.IdentificadorMatriz != "1" && r.IdentificadorMatriz != "2" {
		return errors.New("indicador de matriz/filial inválido")
	}
	if err := dates(&r.DataSituacaoCadastral, &r.DataInicioAtividade, &r.DataSituacaoEspecial); err != nil {
		return err
	}
	trade := publicName(r.NomeFantasia)
	result, err := l.insert.ExecContext(l.ctx, cnpj, r.IdentificadorMatriz, trade, registry.Fold(trade),
		r.SituacaoCadastral, r.DataSituacaoCadastral, r.MotivoSituacao, r.CidadeExterior,
		r.Pais, r.DataInicioAtividade, r.CNAEPrincipal, r.UF, r.Municipio, r.SituacaoEspecial,
		r.DataSituacaoEspecial, cnpj[:8])
	if err != nil {
		return err
	}
	if rows, err := result.RowsAffected(); err != nil {
		return err
	} else if rows != 1 {
		return errors.New("estabelecimento sem empresa")
	}
	for code := range strings.SplitSeq(r.CNAESecundaria, ",") {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		result, err := l.secondary.ExecContext(l.ctx, cnpj, code)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		l.secondaryRows += n
	}
	return nil
}

var masked = regexp.MustCompile(`^\*{3}([0-9*]{6}|\.[0-9*]{3}\.[0-9*]{3}-)\*{2}$`)
var cpf = regexp.MustCompile(`\b[0-9]{3}\.?[0-9]{3}\.?[0-9]{3}-?[0-9]{2}\b`)

func publicName(name string) string {
	return cpf.ReplaceAllString(name, "***.***.***-**")
}

func option(s string) bool { return s == "" || s == "S" || s == "N" }

func dates(fields ...*string) error {
	for _, field := range fields {
		if *field == "" || *field == "00000000" {
			*field = ""
			continue
		}
		date, err := time.Parse("20060102", *field)
		if err != nil || date.Year() == 0 {
			return errors.New("data inválida")
		}
		*field = date.Format(time.DateOnly)
	}
	return nil
}
