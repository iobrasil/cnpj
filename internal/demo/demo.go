// Package demo exercises the actual importer with a tiny, fictitious monthly
// inventory. It never downloads data or reads the user's production directory.
package demo

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/iobrasil/cnpj/internal/importer"
	"github.com/iobrasil/cnpj/internal/screening"
)

const (
	Origin = "https://example.invalid/iobrasil/demonstracao"
	Period = "2026-07"
	Head   = "00123456000149"
	Branch = "00123456000220"
	Alpha  = "12ABC34501DE35"
)

type file struct {
	Kind   string `json:"tipo"`
	Name   string `json:"nome"`
	Path   string `json:"caminho"`
	Size   int    `json:"tamanho"`
	Digest string `json:"sha256"`
}

func establishment(id, kind, title, uf, city, cnae, opened string) []string {
	row := make([]string, 30)
	row[0], row[1], row[2], row[3], row[4] = id[:8], id[8:12], id[12:], kind, title
	row[5], row[6], row[7], row[10], row[11] = "02", opened, "00", opened, cnae
	row[19], row[20] = uf, city
	return row
}

func rows() map[string][][]string {
	inputs := map[string][][]string{
		"Cnaes":         {{"6201501", "Desenvolvimento de programas de computador sob encomenda"}, {"6204000", "Consultoria em tecnologia da informação"}, {"8211300", "Serviços combinados de escritório e apoio administrativo"}},
		"Municipios":    {{"7107", "São Paulo"}, {"6001", "Rio de Janeiro"}, {"7535", "Curitiba"}},
		"Motivos":       {{"00", "Sem motivo"}},
		"Paises":        {{"105", "Brasil"}},
		"Naturezas":     {{"2062", "Sociedade Empresária Limitada"}},
		"Qualificacoes": {{"22", "Sócio"}, {"49", "Sócio-administrador"}},
		"Simples":       {{Head[:8], "S", "20230201", "", "N", "", ""}, {Alpha[:8], "N", "", "", "N", "", ""}},
	}
	ids := []string{Head, Alpha, "00010099000102", "00770003000104", "00770004000159", "00770005000101", "00770006000148", "00770007000192", "00770008000137", "00770009000181"}
	for i, id := range ids {
		name := fmt.Sprintf("Exemplo %02d Serviços Ltda", i)
		records := [][]string{establishment(id, "1", fmt.Sprintf("Escritório Exemplo %02d", i), "PR", "7535", "8211300", fmt.Sprintf("20260%d01", 1+i%6))}
		switch id {
		case Head:
			name = "Aurora Tecnologia Exemplo Ltda"
			records = [][]string{
				establishment(Head, "1", "Aurora Sistemas", "SP", "7107", "6201501", "20230201"),
				establishment(Branch, "2", "Aurora Rio", "RJ", "6001", "6204000", "20250512"),
			}
			records[0][12] = "6204000"
		case Alpha:
			name = "Ipê Digital Exemplo Ltda"
			records = [][]string{establishment(id, "1", "Ipê Digital", "SP", "7107", "6201501", "20260701")}
			records[0][12] = "6204000"
		}
		inputs[fmt.Sprintf("Empresas%d", i)] = [][]string{{id[:8], name, "2062", "49", "10000,00", "01", ""}}
		inputs[fmt.Sprintf("Estabelecimentos%d", i)] = records
		inputs[fmt.Sprintf("Socios%d", i)] = [][]string{{id[:8], "2", "", "***********", "49", records[0][10], "", "", "", "", "0"}}
	}
	return inputs
}

// Inventory generates all 37 parts for offline tests of the collector and importer.
func Inventory() (map[string][]byte, error) {
	files := make(map[string][]byte)
	for name, rows := range rows() {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		member, err := w.Create(name + ".csv")
		if err != nil {
			return nil, err
		}
		csvWriter := csv.NewWriter(member)
		csvWriter.Comma = ';'
		if err := csvWriter.WriteAll(rows); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		files[name+".zip"] = buf.Bytes()
	}
	return files, nil
}

// Seed requires an empty directory so a sample cannot supersede a real load.
func Seed(ctx context.Context, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("diretório da demonstração precisa estar vazio")
	}
	if err := os.Mkdir(filepath.Join(dir, Period), 0700); err != nil {
		return err
	}
	files, err := Inventory()
	if err != nil {
		return err
	}
	manifest := struct {
		Origin string `json:"origem"`
		Period string `json:"competencia"`
		Files  []file `json:"arquivos"`
	}{Origin: Origin, Period: Period}
	for name, data := range files {
		path := Period + "/" + name
		if err := os.WriteFile(filepath.Join(dir, path), data, 0600); err != nil {
			return err
		}
		kind := strings.ToLower(strings.TrimRight(strings.TrimSuffix(name, ".zip"), "0123456789"))
		manifest.Files = append(manifest.Files, file{kind, name, path, len(data), fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Name < manifest.Files[j].Name })
	payload, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "latest.json")
	if err := os.WriteFile(path, payload, 0600); err != nil {
		return err
	}
	if err := importer.Run(ctx, path, dir); err != nil {
		return err
	}
	// Two empty loads and two missing loads make absence and outage visible.
	for _, source := range []string{"ceis", "cnep"} {
		header := fmt.Sprintf(`{"fonte":%q,"origem":%q,"competencia":"2026-07-15","coletado_em":"2026-07-16T09:00:00Z","cobertura":"completa","escopo":"Conjunto fictício de demonstração"}`, source, Origin+"/"+source)
		if err := screening.Import(ctx, dir, strings.NewReader(header)); err != nil {
			return err
		}
	}
	// A fictional procurement, no negative assertion about any real company.
	return screening.Import(ctx, dir, strings.NewReader(`{"fonte":"pncp","origem":"https://example.invalid/iobrasil/demonstracao/pncp","competencia":"2026-07-15","coletado_em":"2026-07-16T09:00:00Z","cobertura":"parcial","escopo":"Exemplo fictício de um contrato"}
{"cnpj":"00123456000149","referencia":"DEMO-01","situacao":"Contrato de demonstração"}
`))
}
