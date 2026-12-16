package exportimport

import (
	"archive/zip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"zlauncher/internal/instance"
)

const MaxUncompressed = 4 << 30
const MaxEntries = 100000

const maxManifestBytes = 1 << 20

type zipEntry struct {
	file  *zip.File
	clean string
}

func Import(s *instance.Store, zipPath string) (*instance.Instance, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("não foi possível abrir o arquivo zip: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > MaxEntries {
		return nil, errors.New("arquivo inválido: contém arquivos demais")
	}

	var manifestFile *zip.File
	entries := make([]zipEntry, 0, len(zr.File))

	// Step 1: validate all entries before creating anything on disk.
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("arquivo inválido: links simbólicos não são permitidos")
		}
		if (f.Mode()&os.ModeType) != 0 && !f.Mode().IsDir() {
			return nil, errors.New("arquivo inválido: tipo de entrada não suportado")
		}
		clean, err := validateEntryName(f.Name)
		if err != nil {
			return nil, err
		}
		if clean == "zlauncher-instance.json" {
			if f.FileInfo().IsDir() || manifestFile != nil {
				return nil, errors.New("arquivo inválido: zlauncher-instance.json inválido")
			}
			manifestFile = f
			continue
		}
		entries = append(entries, zipEntry{file: f, clean: clean})
	}

	if manifestFile == nil {
		return nil, errors.New("arquivo inválido: falta zlauncher-instance.json")
	}

	in, err := readManifest(manifestFile)
	if err != nil {
		return nil, err
	}

	if in.FormatVersion != 1 {
		return nil, fmt.Errorf("versão de formato não suportada: %d", in.FormatVersion)
	}
	if in.Loader.Type != "vanilla" && in.Loader.Type != "fabric" {
		return nil, fmt.Errorf("loader não suportado: %s", in.Loader.Type)
	}
	if strings.TrimSpace(in.MinecraftVersion) == "" {
		return nil, errors.New("arquivo inválido: versão do Minecraft ausente")
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "Instância importada"
	}
	if in.ExtraJVMArgs == nil {
		in.ExtraJVMArgs = []string{}
	}

	maxMem := instance.MaxMemoryMB(instance.TotalRAMMB())
	if in.MemoryMB > maxMem {
		in.MemoryMB = maxMem
	}

	// Step 2: extract into a temp directory inside Root/instances.
	instancesDir := filepath.Join(s.Root, "instances")
	if err := os.MkdirAll(instancesDir, 0o755); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(instancesDir, ".import-*")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmpDir)
		}
	}()

	if err := os.MkdirAll(filepath.Join(tmpDir, "minecraft"), 0o755); err != nil {
		return nil, err
	}

	var totalWritten int64
	for _, e := range entries {
		dest := filepath.Join(tmpDir, filepath.FromSlash(e.clean))
		if !isWithinDir(tmpDir, dest) {
			return nil, errors.New("arquivo inválido: caminho fora do diretório destino")
		}
		if e.file.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		n, err := extractFile(e.file, dest, MaxUncompressed-totalWritten)
		if err != nil {
			return nil, err
		}
		totalWritten += n
	}

	in.Name = s.UniqueName(in.Name)
	id, err := newInstanceID(s, in.Name)
	if err != nil {
		return nil, err
	}
	in.ID = id
	in.CreatedAt = time.Now().UTC()
	in.LastPlayedAt = nil

	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(tmpDir, "instance.json"), data, 0o644); err != nil {
		return nil, err
	}

	// Step 3: atomic rename into final location.
	if err := os.Rename(tmpDir, s.Dir(id)); err != nil {
		return nil, err
	}
	ok = true
	return in, nil
}

func validateEntryName(name string) (string, error) {
	if name == "" {
		return "", errors.New("arquivo inválido: nome de entrada vazio")
	}
	if strings.Contains(name, `\`) {
		return "", errors.New("arquivo inválido: separador de caminho inválido")
	}
	if strings.HasPrefix(name, "/") {
		return "", errors.New("arquivo inválido: caminho absoluto não é permitido")
	}
	if len(name) >= 2 && name[1] == ':' && ((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z')) {
		return "", errors.New("arquivo inválido: caminho absoluto não é permitido")
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", errors.New("arquivo inválido: caminho fora do diretório destino")
		}
	}

	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return "", errors.New("arquivo inválido: nome de entrada vazio")
	}
	clean := path.Clean(trimmed)
	if path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("arquivo inválido: caminho fora do diretório destino")
	}
	if clean != "zlauncher-instance.json" && clean != "minecraft" && !strings.HasPrefix(clean, "minecraft/") {
		return "", fmt.Errorf("arquivo inválido: entrada não permitida: %s", clean)
	}
	return clean, nil
}

func readManifest(f *zip.File) (*instance.Instance, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxManifestBytes {
		return nil, errors.New("arquivo inválido: zlauncher-instance.json grande demais")
	}

	var in instance.Instance
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, fmt.Errorf("arquivo inválido: zlauncher-instance.json corrompido: %w", err)
	}
	return &in, nil
}

func extractFile(f *zip.File, dest string, remaining int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, err
	}
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}

	n, err := io.Copy(out, io.LimitReader(rc, remaining+1))
	if err != nil {
		out.Close()
		return 0, err
	}
	if n > remaining {
		out.Close()
		return 0, errors.New("arquivo excede o tamanho máximo permitido")
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	return n, nil
}

func isWithinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func newInstanceID(s *instance.Store, name string) (string, error) {
	base := instance.Slug(name)
	for range 16 {
		var buf [2]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		id := base + "-" + hex.EncodeToString(buf[:])
		if _, err := os.Stat(s.Dir(id)); errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
	}
	return "", errors.New("não foi possível gerar um identificador único para a instância")
}
