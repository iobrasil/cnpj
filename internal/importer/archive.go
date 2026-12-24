package importer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/iobrasil/cnpj/internal/registry"
	"github.com/iobrasil/cnpj/parser"
)

var kinds = []string{"empresas", "estabelecimentos", "socios", "simples", "cnaes", "municipios", "paises", "naturezas", "qualificacoes", "motivos"}

type manifest struct {
	registry.Metadata
	Observed string    `json:"observado_em,omitempty"`
	Files    []archive `json:"arquivos"`
}

type archive struct {
	Kind   string `json:"tipo"`
	Name   string `json:"nome"`
	Path   string `json:"caminho"`
	Size   int64  `json:"tamanho"`
	SHA256 string `json:"sha256"`
}

func readManifest(name string) (manifest, error) {
	var m manifest
	f, err := os.Open(name)
	if err != nil {
		return m, err
	}
	defer f.Close()
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return m, err
	}
	if len(data) > maxBytes {
		return m, errors.New("manifesto excede 1 MiB")
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("manifesto: %w", err)
	}
	if _, err = time.Parse("2006-01", m.Period); err != nil {
		return m, errors.New("competência inválida")
	}
	u, err := url.Parse(m.Source)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return m, errors.New("origem inválida")
	}
	// Recheck collector manifests here too. A removed last part leaves no
	// numbering gap and would otherwise look like a complete group.
	full := m.Observed != "" || strings.EqualFold(u.Hostname(), "arquivos.receitafederal.gov.br")
	if m.Observed != "" {
		if _, err := time.Parse(time.RFC3339, m.Observed); err != nil {
			return m, errors.New("data de observação inválida")
		}
	}
	if full && len(m.Files) != 37 {
		return m, errors.New("inventário mensal incompleto ou alterado: esperados 37 arquivos")
	}
	seen := make(map[string]bool)
	present := make(map[string]bool)
	for i, a := range m.Files {
		digest, err := hex.DecodeString(a.SHA256)
		if err != nil || len(digest) != sha256.Size || a.Size <= 0 || a.Size > 5<<30 || !slices.Contains(kinds, a.Kind) {
			return m, fmt.Errorf("arquivo %d: metadados inválidos", i+1)
		}
		key := strings.ToLower(a.Name)
		if !safePath(a.Path) || path.Base(a.Path) != a.Name || !strings.HasSuffix(key, ".zip") || seen[key] {
			return m, fmt.Errorf("arquivo %d: caminho inválido ou repetido", i+1)
		}
		if first, _, _ := strings.Cut(a.Path, "/"); first != m.Period {
			return m, fmt.Errorf("arquivo %d fora da competência", i+1)
		}
		if full {
			base := strings.TrimSuffix(key, ".zip")
			if a.Kind == "empresas" || a.Kind == "estabelecimentos" || a.Kind == "socios" {
				if len(base) != len(a.Kind)+1 || base[len(a.Kind)] < '0' || base[len(a.Kind)] > '9' {
					return m, fmt.Errorf("arquivo %d: parte mensal inválida", i+1)
				}
				base = base[:len(a.Kind)]
			}
			if base != a.Kind {
				return m, fmt.Errorf("arquivo %d: nome incompatível com tipo", i+1)
			}
		}
		seen[key], present[a.Kind] = true, true
	}
	for _, kind := range kinds {
		if !present[kind] {
			return m, fmt.Errorf("manifesto incompleto: falta %s", kind)
		}
	}
	// Insert parent rows first, regardless of the manifest's ordering.
	slices.SortFunc(m.Files, func(a, b archive) int {
		if a.Kind == b.Kind {
			return strings.Compare(a.Name, b.Name)
		}
		return slices.Index(kinds, a.Kind) - slices.Index(kinds, b.Kind)
	})
	return m, nil
}

func safePath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00") && filepath.IsLocal(filepath.FromSlash(name))
}

func (a archive) read(ctx context.Context, root *os.Root, accept func(any) error) error {
	f, err := root.Open(filepath.FromSlash(a.Path))
	if err != nil {
		return err
	}
	defer f.Close()
	if err := a.verify(ctx, f); err != nil {
		return err
	}
	return a.decode(f, accept)
}

func (a archive) verify(ctx context.Context, f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != a.Size {
		return errors.New("tamanho ou tipo de arquivo divergente")
	}
	hash := sha256.New()
	for remaining := a.Size; remaining > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(hash, f, min(remaining, 4<<20))
		if err != nil {
			return err
		}
		remaining -= n
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), a.SHA256) {
		return errors.New("SHA-256 divergente")
	}
	return nil
}

func (a archive) decode(f *os.File, accept func(any) error) error {
	// Reuse the verified handle. No extraction or path lookup for ZIP members.
	z, err := zip.NewReader(f, a.Size)
	if err != nil {
		return err
	}
	if len(z.File) == 0 || len(z.File) > 1000 {
		return errors.New("quantidade de entradas do ZIP inválida")
	}
	seen := make(map[string]bool)
	remaining := uint64(64 << 30)
	for _, entry := range z.File {
		key := strings.ToLower(entry.Name)
		if !safePath(entry.Name) || !entry.Mode().IsRegular() || seen[key] || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > remaining {
			return errors.New("entrada de ZIP inválida, repetida ou acima do limite")
		}
		seen[key] = true
		remaining -= entry.UncompressedSize64
		src, err := entry.Open()
		if err != nil {
			return err
		}
		crc := crc32.NewIEEE()
		err = parser.Read(io.TeeReader(src, crc), a.Kind, accept)
		closeErr := src.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if crc.Sum32() != entry.CRC32 {
			return zip.ErrChecksum
		}
	}
	return nil
}
