// Package parser reads Receita Federal's headerless CNPJ files one record at a time.
package parser

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

type PartnerData struct {
	Root, Kind, Name, Document, Qualification, Joined, Country, AgeBand string
}

type SimplesData struct {
	Root, Opted, Since, Until, MEI, MEISince, MEIUntil string
}

type DomainData struct {
	Code, Label string
}

// Read sends *EnterpriseData, *EstablishmentData, *PartnerData, *SimplesData
// or *DomainData to accept. The callback may stop the stream with an error.
func Read(src io.Reader, kind string, accept func(any) error) error {
	switch kind {
	case "empresas":
		return stream(src, 7, func(row []string) error { return accept((&EnterpriseData{}).decode(row)) })
	case "estabelecimentos":
		return stream(src, 30, func(row []string) error { return accept((&EstablishmentData{}).decode(row)) })
	case "socios":
		return stream(src, 11, func(r []string) error {
			// Omit representative data (7..9) and individual names at the boundary.
			p := &PartnerData{Root: r[0], Kind: r[1], Document: r[3], Qualification: r[4], Joined: r[5], Country: r[6], AgeBand: r[10]}
			if p.Kind == "1" {
				p.Name = r[2]
			}
			return accept(p)
		})
	case "simples":
		return stream(src, 7, func(r []string) error {
			return accept(&SimplesData{r[0], r[1], r[2], r[3], r[4], r[5], r[6]})
		})
	case "cnaes", "municipios", "paises", "naturezas", "qualificacoes", "motivos":
		return stream(src, 2, func(r []string) error { return accept(&DomainData{r[0], r[1]}) })
	default:
		return errors.New("tipo de arquivo desconhecido")
	}
}

const maxRecord = 64 << 10

func stream(src io.Reader, columns int, accept func([]string) error) error {
	input := bufio.NewReader(src)
	if prefix, _ := input.Peek(3); string(prefix) == "\xef\xbb\xbf" {
		_, _ = input.Discard(3)
	}
	// Allow one extra byte to distinguish the last record from a truncated read.
	limit := &io.LimitedReader{R: input, N: maxRecord + 1}
	reader := csv.NewReader(limit)
	reader.Comma = ';'
	reader.ReuseRecord = true
	reader.FieldsPerRecord = columns
	for n := 1; ; n++ {
		before := reader.InputOffset()
		row, err := reader.Read()
		consumed := reader.InputOffset() - before
		if consumed > maxRecord {
			return fmt.Errorf("registro %d excede %d bytes", n, maxRecord)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("registro %d: %w", n, err)
		}
		// Bytes read ahead by encoding/csv are already charged to the next record.
		limit.N += consumed
		for i, field := range row {
			if strings.IndexByte(field, 0) >= 0 {
				return fmt.Errorf("registro %d: byte nulo", n)
			}
			if !utf8.ValidString(field) {
				field, err = charmap.ISO8859_1.NewDecoder().String(field)
				if err != nil {
					return fmt.Errorf("registro %d: %w", n, err)
				}
			}
			row[i] = strings.TrimSpace(field)
		}
		if err := accept(row); err != nil {
			return fmt.Errorf("registro %d: %w", n, err)
		}
	}
}

// Parser keeps the release's file constructors and persistence callback.
type Parser interface {
	columns() int
	decode([]string) any
	Persist(map[uint64]any) error
}

type parser struct{ temp Parser }

func New(p Parser) *parser { return &parser{temp: p} }

// Run delivers bounded batches keyed by record number, avoiding hash collisions
// and the loss of establishments that share a company root.
func (p *parser) Run(fileName string) error {
	file, err := os.Open(fileName)
	if err != nil {
		return err
	}
	defer file.Close()
	var number uint64
	batch := make(map[uint64]any)
	err = stream(file, p.temp.columns(), func(row []string) error {
		number++
		batch[number] = p.temp.decode(row)
		if len(batch) < 1024 {
			return nil
		}
		err := p.temp.Persist(batch)
		batch = make(map[uint64]any)
		return err
	})
	if err != nil || len(batch) == 0 {
		return err
	}
	return p.temp.Persist(batch)
}
