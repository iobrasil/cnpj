// Package lookup reads one establishment and its company's public records
// from a single registry snapshot.
package lookup

import (
	"regexp"

	"github.com/iobrasil/cnpj/internal/identifier"
)

// Dossier keeps source codes separate from the labels in this period.
type Dossier struct {
	CNPJ               string     `json:"cnpj"`
	Name               string     `json:"razao_social"`
	TradeName          string     `json:"nome_fantasia"`
	Kind               string     `json:"tipo"`
	KindDescription    string     `json:"tipo_descricao"`
	Opened             string     `json:"data_abertura"`
	Status             string     `json:"situacao"`
	StatusDescription  string     `json:"situacao_descricao"`
	StatusDate         string     `json:"data_situacao"`
	Reason             string     `json:"motivo_situacao"`
	ReasonDescription  string     `json:"motivo_situacao_descricao"`
	SpecialStatus      string     `json:"situacao_especial"`
	SpecialDate        string     `json:"data_situacao_especial"`
	CNAE               string     `json:"cnae_principal"`
	CNAEDescription    string     `json:"cnae_principal_descricao"`
	SecondaryCNAEs     []Activity `json:"cnaes_secundarios"`
	City               string     `json:"municipio"`
	CityDescription    string     `json:"municipio_descricao"`
	UF                 string     `json:"uf"`
	ForeignCity        string     `json:"cidade_exterior"`
	Country            string     `json:"pais"`
	CountryDescription string     `json:"pais_descricao"`
	Nature             string     `json:"natureza_juridica"`
	NatureDescription  string     `json:"natureza_juridica_descricao"`
	Size               string     `json:"porte"`
	SizeDescription    string     `json:"porte_descricao"`
	Capital            string     `json:"capital_social"`
	Simples            *Simples   `json:"simples"`
	Partners           []Partner  `json:"socios"`
	Source             string     `json:"origem"`
	Period             string     `json:"competencia"`
}

type Activity struct {
	Code        string `json:"codigo"`
	Description string `json:"descricao"`
}

// Simples uses nil for an unknown option, distinct from an explicit "N".
type Simples struct {
	Opted    *bool  `json:"optante"`
	Since    string `json:"data_opcao"`
	Until    string `json:"data_exclusao"`
	MEI      *bool  `json:"mei"`
	MEISince string `json:"data_opcao_mei"`
	MEIUntil string `json:"data_exclusao_mei"`
}

type Partner struct {
	Kind                     string `json:"tipo"`
	KindDescription          string `json:"tipo_descricao"`
	Name                     string `json:"razao_social,omitempty"`
	Document                 string `json:"documento,omitempty"`
	Qualification            string `json:"qualificacao"`
	QualificationDescription string `json:"qualificacao_descricao"`
	Joined                   string `json:"data_entrada"`
}

// Fixed domains from the Receita Federal open data layout. Unknown codes
// remain available verbatim with an empty description.
var (
	kinds    = map[string]string{"1": "Matriz", "2": "Filial"}
	statuses = map[string]string{
		"01": "Nula", "02": "Ativa", "03": "Suspensa", "04": "Inapta", "08": "Baixada",
	}
	sizes = map[string]string{
		"00": "Não informado", "01": "Microempresa", "03": "Empresa de pequeno porte", "05": "Demais",
	}
	partnerKinds = map[string]string{
		"1": "Pessoa jurídica", "2": "Pessoa física", "3": "Estrangeiro",
	}
	maskedCPF = regexp.MustCompile(`^\*{3}([0-9*]{6}|\.[0-9*]{3}\.[0-9*]{3}-)\*{2}$`)
)

func option(code string) *bool {
	if code != "S" && code != "N" {
		return nil
	}
	value := code == "S"
	return &value
}

// Recheck documents at the public boundary, including for older snapshots.
func (p *Partner) setIdentity(name, document string) {
	switch p.Kind {
	case "1":
		if _, err := identifier.Normalize(document); err == nil {
			p.Name, p.Document = name, document
		}
	case "2":
		if maskedCPF.MatchString(document) {
			p.Document = document
		}
	}
}
