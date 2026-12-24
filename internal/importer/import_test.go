package importer

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iobrasil/cnpj/internal/registry"
	"github.com/stretchr/testify/require"
)

func makeArchive(t *testing.T, dir, period, kind, name, member, body string) archive {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create(member)
	require.NoError(t, err)
	_, err = f.Write([]byte(body))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	sum := fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
	rel := period + "/" + sum + "/" + name + ".zip"
	dest := filepath.Join(dir, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0700))
	require.NoError(t, os.WriteFile(dest, b.Bytes(), 0600))
	return archive{Kind: kind, Name: name + ".zip", Path: rel, Size: int64(b.Len()), SHA256: sum}
}

func establishment(cnpj, kind string) string {
	fields := make([]string, 30)
	copy(fields, []string{cnpj[:8], cnpj[8:12], cnpj[12:], kind, "São José", "02", "20240731", "00", "", "", "20240229", "0111301", "0123456,0123456, 0222222"})
	fields[19], fields[20], fields[27], fields[29] = "SP", "0001", "privado@example.invalid", "00000000"
	return strings.Join(fields, ";") + "\n"
}

func fixture(t *testing.T, dir, period string) manifest {
	t.Helper()
	m := manifest{Metadata: registry.Metadata{Period: period, Source: "https://example.invalid/receita/"}}
	add := func(kind, name, body string) {
		m.Files = append(m.Files, makeArchive(t, dir, period, kind, name, "dados.csv", body))
	}
	add("estabelecimentos", "Estabelecimentos0", establishment("12ABC345000188", "1")+establishment("00000000000191", "1"))
	add("estabelecimentos", "Estabelecimentos1", establishment("12ABC34501DE35", "2"))
	add("empresas", "Empresas0", "12ABC345;\"A\xc7\xc3O; LOJA\";2062;01;12,34;03;\n00000000;Teste;2062;01;0,00;01;\n")
	add("socios", "Socios0", "12ABC345;2;PESSOA;***000000**;01;20240601;;***000000**;REPRESENTANTE;09;3\n"+
		"12ABC345;2;PESSOA;00000000000;02;00000000;;;;;4\n"+
		"12ABC345;1;COMERCIAL;00000000000191;03;20231201;001;;;;0\n")
	add("simples", "Simples", "12ABC345;S;20240102;00000000;N;;\n")
	for _, kind := range kinds[4:] {
		add(kind, kind, "01;Descrição\n")
	}
	return m
}

func save(t *testing.T, dir string, m manifest) string {
	t.Helper()
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	file := filepath.Join(dir, "latest.json")
	require.NoError(t, os.WriteFile(file, raw, 0600))
	return file
}

func check(t *testing.T, s *registry.Snapshot, want, query string) {
	t.Helper()
	var got string
	require.NoError(t, s.DB.QueryRow(query).Scan(&got))
	require.Equal(t, want, got)
}

func TestPublication(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	m := fixture(t, src, "2026-07")
	file := save(t, src, m)
	for range 2 {
		require.NoError(t, Run(t.Context(), file, dst))
		s, err := registry.Open(t.Context(), dst)
		require.NoError(t, err)
		require.Equal(t, m.Metadata, s.Meta)
		check(t, s, "2", "SELECT count(*) FROM companies")
		check(t, s, "AÇÃO; LOJA|ACAO; LOJA|12,34", "SELECT name||'|'||name_key||'|'||capital FROM companies WHERE root='12ABC345'")
		check(t, s, "3", "SELECT count(*) FROM establishments")
		check(t, s, "1", "SELECT kind FROM establishments WHERE cnpj='12ABC345000188'")
		check(t, s, "2|SAO JOSE|2024-02-29|0001|", "SELECT kind||'|'||trade_key||'|'||opened||'|'||city||'|'||special_date FROM establishments WHERE cnpj='12ABC34501DE35'")
		check(t, s, "6", "SELECT count(*) FROM secondary_cnaes")
		check(t, s, "3", "SELECT count(*) FROM partners")
		check(t, s, "***000000**|2024-06-01", "SELECT name||document||'|'||joined FROM partners WHERE qualification='01'")
		check(t, s, "", "SELECT name||document||joined FROM partners WHERE qualification='02'")
		check(t, s, "COMERCIAL00000000000191", "SELECT name||document FROM partners WHERE kind='1'")
		check(t, s, "S2024-01-02N", "SELECT opted||since||until_date||mei||mei_since||mei_until FROM simples")
		check(t, s, "6", "SELECT count(DISTINCT kind) FROM domains WHERE code='01' AND label='Descrição'")
		require.NoError(t, s.Close())
	}
	published, err := filepath.Glob(filepath.Join(dst, "rfb-*.sqlite"))
	require.NoError(t, err)
	require.Len(t, published, 1, "repetir a mesma competência não duplica o banco")
	old, err := registry.Open(t.Context(), dst)
	require.NoError(t, err)
	defer old.Close()
	require.NoError(t, Run(t.Context(), save(t, src, fixture(t, src, "2026-08")), dst))
	check(t, old, "2026-07", "SELECT period FROM metadata")
	current, err := registry.Open(t.Context(), dst)
	require.NoError(t, err)
	defer current.Close()
	require.Equal(t, "2026-08", current.Meta.Period)
}

func TestRecheckHistoricalManifest(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	m := fixture(t, src, "2026-07")
	live := save(t, src, m)
	require.NoError(t, Run(t.Context(), live, dst))
	before, err := os.ReadFile(filepath.Join(dst, "CURRENT"))
	require.NoError(t, err)
	path := filepath.Join(src, m.Period, "manifesto.json")
	raw, err := os.ReadFile(live)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	require.NoError(t, Run(t.Context(), path, dst))
	file := filepath.Join(src, filepath.FromSlash(m.Files[0].Path))
	b, err := os.ReadFile(file)
	require.NoError(t, err)
	b[len(b)-1] ^= 1
	require.NoError(t, os.WriteFile(file, b, 0600))
	require.ErrorContains(t, Run(t.Context(), live, dst), "SHA-256")
	after, err := os.ReadFile(filepath.Join(dst, "CURRENT"))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestCollectorInventory(t *testing.T) {
	src := t.TempDir()
	m := fixture(t, src, "2026-07")
	m.Observed = "2026-08-15T00:00:00Z"
	_, err := readManifest(save(t, src, m))
	require.ErrorContains(t, err, "37 arquivos")
	m.Observed = ""
	m.Source = "https://arquivos.receitafederal.gov.br/index.php/s/exemplo"
	_, err = readManifest(save(t, src, m))
	require.ErrorContains(t, err, "37 arquivos")
}

func TestRollback(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	require.NoError(t, Run(t.Context(), save(t, src, fixture(t, src, "2026-07")), dst))
	pointer := func() string {
		b, err := os.ReadFile(filepath.Join(dst, "CURRENT"))
		require.NoError(t, err)
		return string(b)
	}
	before := pointer()
	valid := fixture(t, src, "2026-08")
	for name, change := range map[string]func(*manifest){
		"missing":     func(m *manifest) { m.Files = m.Files[:len(m.Files)-1] },
		"duplicate":   func(m *manifest) { m.Files = append(m.Files, m.Files[3]) },
		"traversal":   func(m *manifest) { m.Files[0].Path = "2026-08/../Estabelecimentos0.zip" },
		"wrongPeriod": func(m *manifest) { m.Files[0].Path = "2026-07/Estabelecimentos0.zip" },
		"size":        func(m *manifest) { m.Files[0].Size++ },
		"digest":      func(m *manifest) { m.Files[0].SHA256 = strings.Repeat("0", 64) },
		"zipPath":     func(m *manifest) { m.Files[3] = makeArchive(t, src, m.Period, "socios", "Socios0", "../dados", "x") },
		"dv": func(m *manifest) {
			m.Files[1] = makeArchive(t, src, m.Period, "estabelecimentos", "Estabelecimentos1", "dados", establishment("12ABC34501DE36", "2"))
		},
		"orphan": func(m *manifest) {
			m.Files[1] = makeArchive(t, src, m.Period, "estabelecimentos", "Estabelecimentos1", "dados", establishment("ABCDEFGHIJKL80", "2"))
		},
		"invalidDate": func(m *manifest) {
			m.Files[4] = makeArchive(t, src, m.Period, "simples", "Simples", "dados", "12ABC345;S;20230229;;N;;")
		},
		"lastPart": func(m *manifest) {
			m.Files[len(m.Files)-1] = makeArchive(t, src, m.Period, "motivos", "motivos", "dados", "01;Ok\n02;truncado;extra")
		},
		"duplicateKey": func(m *manifest) {
			m.Files[len(m.Files)-1] = makeArchive(t, src, m.Period, "motivos", "motivos", "dados", "01;Ok\n01;repetido")
		},
	} {
		t.Run(name, func(t *testing.T) {
			next := valid
			next.Files = append([]archive(nil), valid.Files...)
			change(&next)
			require.Error(t, Run(t.Context(), save(t, src, next), dst))
			require.Equal(t, before, pointer())
			s, err := registry.Open(t.Context(), dst)
			require.NoError(t, err)
			defer s.Close()
			require.Equal(t, "2026-07", s.Meta.Period)
			check(t, s, "3", "SELECT count(*) FROM establishments")
		})
	}
}

func TestPersonalNames(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	m := fixture(t, src, "2026-07")
	m.Files[2] = makeArchive(t, src, m.Period, "empresas", "Empresas0", "dados",
		"12ABC345;PESSOA A;4120;;;;\n00000000;PESSOA B;4138;;;;\nABCDEFGH;PESSOA C;4146;;;;\n"+
			"1345C3A5;Oficina 000.000.000-00;2135;;;;\n90021382;Empresa 00000000000 LTDA;2062;;;;\n")
	m.Files = append(m.Files, makeArchive(t, src, m.Period, "estabelecimentos", "Estabelecimentos2", "dados", establishment("ABCDEFGHIJKL80", "1")))
	require.NoError(t, Run(t.Context(), save(t, src, m), dst))
	s, err := registry.Open(t.Context(), dst)
	require.NoError(t, err)
	defer s.Close()
	check(t, s, "3", "SELECT count(*) FROM companies WHERE name='' AND name_key=''")
	check(t, s, "4", "SELECT count(*) FROM establishments WHERE trade_name='' AND trade_key=''")
	check(t, s, "", "SELECT name FROM partners WHERE kind='1'")
	check(t, s, "Oficina ***.***.***-**", "SELECT name FROM companies WHERE nature='2135'")
	check(t, s, "Empresa 00000000000 LTDA", "SELECT name FROM companies WHERE nature='2062'")
}
