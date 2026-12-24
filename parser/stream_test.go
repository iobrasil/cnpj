package parser_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iobrasil/cnpj/parser"
	"github.com/stretchr/testify/require"
)

func TestCSV(t *testing.T) {
	src := "\xef\xbb\xbf\"01\";\"A; B \"\"C\"\"\r\nD\"\r\n02;A\xc7\xc3O\n03;São Paulo"
	var got []parser.DomainData
	err := parser.Read(strings.NewReader(src), "municipios", func(v any) error {
		got = append(got, *v.(*parser.DomainData))
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, []parser.DomainData{{Code: "01", Label: "A; B \"C\"\nD"}, {Code: "02", Label: "AÇÃO"}, {Code: "03", Label: "São Paulo"}}, got)
}

func TestStreaming(t *testing.T) {
	stop := errors.New("parar")
	calls := 0
	row := "01;" + strings.Repeat("a", 1800) + "\n"
	err := parser.Read(strings.NewReader(strings.Repeat(row, 1000)+"truncado"), "paises", func(v any) error {
		calls++
		if calls == 1000 {
			return stop
		}
		return nil
	})
	require.ErrorIs(t, err, stop)
	require.Equal(t, 1000, calls)
	for _, src := range []string{"01;campo;extra", "01;\"aberto", "01;\x00", "01;" + strings.Repeat("a", 65536), "01;\"" + strings.Repeat("a\n", 50000) + "\""} {
		require.Error(t, parser.Read(strings.NewReader(src), "paises", func(any) error { t.Fatal("registro inválido aceito"); return nil }))
	}
}

func TestReleaseBatches(t *testing.T) {
	name := filepath.Join(t.TempDir(), "empresas")
	require.NoError(t, os.WriteFile(name, []byte(strings.Repeat("00000000;Loja;1234;01;0,00;01;\n", 1025)), 0600))
	var sizes []int
	p := parser.New(parser.NewEnterprise(func(batch map[uint64]any) error {
		sizes = append(sizes, len(batch))
		return nil
	}))
	require.NoError(t, p.Run(name))
	require.Equal(t, []int{1024, 1}, sizes)
}
