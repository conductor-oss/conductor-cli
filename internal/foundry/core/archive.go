package core

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

const MaxArchiveBytes int64 = 256 << 20

// ArchiveSource accepts a path or a caller-owned reader. A UI can supply either.
// Readers should honor cancellation; CLI stdin is wrapped by the frontend.
type ArchiveSource struct {
	Path     string
	Reader   io.Reader
	FileName string
}
type archive struct {
	file   *os.File
	name   string
	size   int64
	digest string
}

func (a *archive) close() { _ = a.file.Close(); _ = os.Remove(a.file.Name()) }

func (source ArchiveSource) displayName() string {
	if source.Reader != nil {
		return filepath.Base(source.FileName)
	}
	return filepath.Base(source.Path)
}
func openSource(source ArchiveSource) (io.Reader, func(), string, error) {
	if source.Reader != nil {
		return source.Reader, func() {}, source.displayName(), nil
	}
	f, err := os.Open(source.Path)
	if err != nil {
		return nil, nil, "", err
	}
	return f, func() { _ = f.Close() }, source.displayName(), nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
func spool(ctx context.Context, source ArchiveSource) (*archive, error) {
	r, closeSource, name, err := openSource(source)
	if err != nil {
		return nil, err
	}
	defer closeSource()
	if strings.EqualFold(filepath.Ext(name), ".jar") {
		return nil, fault.New(2, "bare JAR uploads are not supported; put the JAR inside a project ZIP")
	}
	f, err := os.CreateTemp("", "conductor-foundry-archive-*")
	if err != nil {
		return nil, err
	}
	a := &archive{file: f, name: name}
	if err = fillArchive(ctx, a, r); err != nil {
		a.close()
		return nil, err
	}
	return a, nil
}
func fillArchive(ctx context.Context, a *archive, r io.Reader) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(a.file, hash), io.LimitReader(contextReader{ctx, r}, MaxArchiveBytes+1))
	if err != nil {
		return err
	}
	if n > MaxArchiveBytes {
		return fault.New(2, "archive exceeds the 256 MiB upload limit")
	}
	a.size = n
	a.digest = hex.EncodeToString(hash.Sum(nil))
	return validateZIP(ctx, a.file, n)
}
func validateZIP(ctx context.Context, r io.ReaderAt, size int64) error {
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], 0); err != nil || string(magic[:]) != "PK\x03\x04" {
		return fault.New(2, "archive must be a non-empty project ZIP")
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return fault.New(2, "invalid ZIP structure")
	}
	if len(z.File) == 0 || len(z.File) > 10000 {
		return fault.New(2, "archive must contain 1..10000 entries")
	}
	specs := 0
	for _, f := range z.File {
		if err = ctx.Err(); err != nil {
			return err
		}
		switch f.Name {
		case "META-INF/MANIFEST.MF":
			return fault.New(2, "bare JAR uploads are not supported; put the JAR inside a project ZIP")
		case "build-spec.yaml", "build-spec.yml", "build-spec.json":
			specs++
		}
	}
	if specs > 1 {
		return fault.New(2, "only one build-spec file may exist at the archive root")
	}
	return nil
}
