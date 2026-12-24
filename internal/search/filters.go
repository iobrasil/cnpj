// Package search finds establishments in a published Receita snapshot.
package search

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/iobrasil/cnpj/internal/registry"
)

const (
	defaultLimit = 20
	maxLimit     = 100
	maxCursor    = 4096
)

type Filters struct {
	Name       string `json:"nome,omitempty"`
	CNAE       string `json:"cnae,omitempty"`
	UF         string `json:"uf,omitempty"`
	City       string `json:"municipio,omitempty"`
	Status     string `json:"situacao,omitempty"`
	Size       string `json:"porte,omitempty"`
	OpenedFrom string `json:"abertura_de,omitempty"`
	OpenedTo   string `json:"abertura_ate,omitempty"`
	After      string `json:"apos,omitempty"`
	Limit      int    `json:"limite,omitempty"`
}

var (
	ufPattern   = regexp.MustCompile(`^(AC|AL|AM|AP|BA|CE|DF|ES|EX|GO|MA|MG|MS|MT|PA|PB|PE|PI|PR|RJ|RN|RO|RR|RS|SC|SE|SP|TO)$`)
	cnaePattern = regexp.MustCompile(`^[0-9]{7}$`)
	cityPattern = regexp.MustCompile(`^[0-9]{4}$`)
	cnpjPattern = regexp.MustCompile(`^[A-Z0-9]{12}[0-9]{2}$`)
)

// Validate checks the request before any database access. A zero Limit in
// Go means the caller omitted it. Explicit HTTP limits must be positive.
func Validate(f Filters) error {
	_, _, err := prepare(f)
	return err
}

func invalid(reason string) error {
	return fmt.Errorf("%w: %s", registry.ErrInvalid, reason)
}

func prepare(f Filters) (Filters, cursor, error) {
	var pos cursor
	if f.Limit < 0 || f.Limit > maxLimit {
		return f, pos, invalid("limite deve estar entre 1 e 100")
	}
	if f.Limit == 0 {
		f.Limit = defaultLimit
	}
	if f.Name != "" {
		if len(f.Name) > 600 || !utf8.ValidString(f.Name) || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 {
			return f, pos, invalid("nome inválido")
		}
		f.Name = registry.Fold(f.Name)
		if n := utf8.RuneCountInString(f.Name); n < 3 || n > 150 {
			return f, pos, invalid("nome deve ter de 3 a 150 caracteres")
		}
	}
	if f.UF != "" {
		if len(f.UF) != 2 || !ufPattern.MatchString(strings.ToUpper(f.UF)) {
			return f, pos, invalid("uf inválida")
		}
		f.UF = strings.ToUpper(f.UF)
	}
	if f.CNAE != "" && !cnaePattern.MatchString(f.CNAE) {
		return f, pos, invalid("cnae deve ter 7 dígitos")
	}
	if f.City != "" && !cityPattern.MatchString(f.City) {
		return f, pos, invalid("municipio deve ter 4 dígitos")
	}
	switch f.Status {
	case "", "01", "02", "03", "04", "08":
	default:
		return f, pos, invalid("situacao inválida")
	}
	switch f.Size {
	case "", "00", "01", "03", "05":
	default:
		return f, pos, invalid("porte inválido")
	}
	for _, date := range []string{f.OpenedFrom, f.OpenedTo} {
		if date != "" {
			if _, err := time.Parse(time.DateOnly, date); err != nil || strings.HasPrefix(date, "0000") {
				return f, pos, invalid("data de abertura inválida, use AAAA-MM-DD")
			}
		}
	}
	if f.OpenedFrom != "" && f.OpenedTo != "" && f.OpenedFrom > f.OpenedTo {
		return f, pos, invalid("abertura_de deve ser anterior ou igual a abertura_ate")
	}
	if f.Name == "" && f.UF == "" && f.City == "" && f.CNAE == "" && f.Status == "" &&
		f.Size == "" && f.OpenedFrom == "" && f.OpenedTo == "" {
		return f, pos, invalid("informe pelo menos um filtro cadastral")
	}
	if f.After != "" {
		if len(f.After) > maxCursor {
			return f, pos, invalid("cursor muito longo")
		}
		data, err := base64.RawURLEncoding.DecodeString(f.After)
		if err != nil || json.Unmarshal(data, &pos) != nil || pos.encode() != f.After ||
			!cnpjPattern.MatchString(pos.CNPJ) || pos.Filters != f.fingerprint() || len(pos.Version) != 43 {
			return f, pos, invalid("cursor inválido ou incompatível com os filtros")
		}
	}
	return f, pos, nil
}

// The two fingerprints detect accidental reuse across requests and snapshots.
// A cursor is only a seek position. It never replaces any SQL predicate.
type cursor struct {
	Key     string `json:"k"`
	CNPJ    string `json:"c"`
	Filters string `json:"f"`
	Version string `json:"v"`
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (f Filters) fingerprint() string {
	f.After, f.Limit = "", 0
	data, _ := json.Marshal(f)
	return digest(data)
}

func (p cursor) encode() string {
	data, _ := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(data)
}
