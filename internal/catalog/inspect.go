package catalog

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// inspectPinnedAt materializes an exact commit from a cached clone into a
// temporary directory without moving the clone's working tree or HEAD. Dry-run
// uses it to resolve the same commit a real pinned install would check out.
func inspectPinnedAt(source Source, repository, commit string) (Materialized, error) {
	commitFingerprint, err := verifyTrustedCommit(source, repository, commit)
	if err != nil {
		return Materialized{}, err
	}
	archive, err := gitArchive(repository, commit)
	if err != nil {
		return Materialized{}, fmt.Errorf("inspect catalog %q commit %s: %w", source.Name, commit, err)
	}
	directory, err := os.MkdirTemp("", "repertoire-inspect-*")
	if err != nil {
		return Materialized{}, fmt.Errorf("inspect catalog %q commit %s: %w", source.Name, commit, err)
	}
	if extractErr := extractArchive(archive, directory); extractErr != nil {
		_ = os.RemoveAll(directory)
		return Materialized{}, fmt.Errorf("inspect catalog %q commit %s: %w", source.Name, commit, extractErr)
	}
	manifest, loose, err := loadCatalog(directory)
	if err != nil {
		_ = os.RemoveAll(directory)
		return Materialized{}, err
	}
	if loose {
		if err := assignLooseCatalogName(&manifest, source.Name, directory); err != nil {
			_ = os.RemoveAll(directory)
			return Materialized{}, err
		}
	}
	materialized := Materialized{
		Source: source, Root: directory, Commit: commit, CommitFingerprint: commitFingerprint,
		Tracking: false, Manifest: manifest, Loose: loose, Pinned: true,
	}
	materialized.cleanup = func() {
		_ = os.RemoveAll(directory)
	}
	return materialized, nil
}

func gitArchive(repository, commit string) ([]byte, error) {
	// #nosec G204 -- repository is the cached catalog clone and commit was validated against commitPattern
	command := exec.Command("git", gitArguments(repository, []string{"archive", "--format=tar", commit})...)
	command.Env = gitEnvironment()
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("%s", detail)
	}
	return stdout.Bytes(), nil
}

func extractArchive(archive []byte, destination string) error {
	reader := tar.NewReader(bytes.NewReader(archive))
	root := filepath.Clean(destination)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeXGlobalHeader || header.Typeflag == tar.TypeXHeader {
			continue
		}
		name := filepath.Clean(filepath.FromSlash(header.Name))
		if name == "." || name == "" {
			continue
		}
		target := filepath.Join(root, name)
		if target != root && !strings.HasPrefix(target, root+string(filepath.Separator)) {
			return fmt.Errorf("archive entry %q escapes checkout", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			// #nosec G301 -- matches a normal git checkout so legacy digest comparisons line up
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			// #nosec G301 -- matches a normal git checkout so legacy digest comparisons line up
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if header.Mode&0o111 != 0 {
				mode = 0o755
			}
			// #nosec G304 -- target is a cleaned archive path contained in the temporary checkout
			file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			// #nosec G110 -- the stream is a git archive from the cached catalog, not network input
			_, copyErr := io.Copy(file, reader)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			// #nosec G301 -- matches a normal git checkout so legacy digest comparisons line up
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(header.Linkname, target); err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive entry %q has unsupported type %d", header.Name, header.Typeflag)
		}
	}
}
