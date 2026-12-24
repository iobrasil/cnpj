// Package screening joins local corporate evidence by full establishment CNPJ.
package screening

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/iobrasil/cnpj/internal/identifier"
)

var sources = []string{"ceis", "cnep", "pgfn_uniao", "pgfn_fgts", "pncp"}

const unavailable = "indisponivel"

type metadata struct {
	Source    string `json:"fonte"`
	Origin    string `json:"origem"`
	Period    string `json:"competencia"`
	Collected string `json:"coletado_em,omitempty"`
	Coverage  string `json:"cobertura"`
	Scope     string `json:"escopo,omitempty"`
}

type evidence struct {
	CNPJ      string `json:"cnpj"`
	Reference string `json:"referencia"`
	Status    string `json:"situacao"`
	URL       string `json:"url,omitempty"`
}

// JSONL records are flat string objects. Duplicate or case-variant keys could
// silently assign an event to the wrong establishment under normal Unmarshal.
func decodeLine(line []byte, fields map[string]*string) bool {
	if !utf8.Valid(line) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(line))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	for d.More() {
		k, err := d.Token()
		key, ok := k.(string)
		if err != nil || !ok || fields[key] == nil {
			return false
		}
		v, err := d.Token()
		value, ok := v.(string)
		if err != nil || !ok {
			return false
		}
		*fields[key] = value
		delete(fields, key)
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}') && d.Decode(new(any)) == io.EOF
}

var quarter = regexp.MustCompile(`^[0-9]{4}-Q[1-4]$`)

func validPeriod(s string) bool {
	_, monthErr := time.Parse("2006-01", s)
	_, dayErr := time.Parse(time.DateOnly, s)
	return monthErr == nil || dayErr == nil || quarter.MatchString(s)
}

// Reject obvious personal identifiers even when they occur in public labels.
var personal = regexp.MustCompile(`(^|[^0-9])([0-9]{3}|\*{3})\.?[0-9]{3}\.?[0-9]{3}-?([0-9]{2}|\*{2})([^0-9]|$)|@`)

func validText(s string, limit int) bool {
	return len(s) <= limit && strings.TrimSpace(s) != "" &&
		strings.IndexFunc(s, unicode.IsControl) < 0 && !personal.MatchString(s)
}

func publicURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(raw) > 1024 ||
		strings.Contains(raw, `\`) {
		return false
	}
	decoded, err := url.QueryUnescape(raw)
	if err != nil || !validText(decoded, 1024) {
		return false
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for key := range params {
		if secretKey.MatchString(key) {
			return false
		}
	}
	return true
}

var secretKey = regexp.MustCompile(`(?i)token|key|secret|senha|password|auth|signature|cpf|email`)

func (m *metadata) parse(line []byte) bool {
	if !decodeLine(line, map[string]*string{
		"fonte": &m.Source, "origem": &m.Origin, "competencia": &m.Period,
		"coletado_em": &m.Collected, "cobertura": &m.Coverage, "escopo": &m.Scope,
	}) {
		return false
	}
	_, err := time.Parse(time.RFC3339, m.Collected)
	return err == nil && slices.Contains(sources, m.Source) && publicURL(m.Origin) &&
		validPeriod(m.Period) && validText(m.Scope, 1024) &&
		(m.Coverage == "completa" || m.Coverage == "parcial" || m.Coverage == unavailable)
}

func parseEvidence(line []byte) (evidence, bool) {
	// Descriptions can contain names and other free text. Never persist them.
	var e evidence
	var description string
	if !decodeLine(line, map[string]*string{
		"cnpj": &e.CNPJ, "referencia": &e.Reference, "situacao": &e.Status,
		"url": &e.URL, "descricao": &description,
	}) {
		return evidence{}, false
	}
	var err error
	e.CNPJ, err = identifier.Normalize(e.CNPJ)
	return e, err == nil && validText(e.Reference, 256) && validText(e.Status, 256) &&
		(e.URL == "" || publicURL(e.URL))
}
