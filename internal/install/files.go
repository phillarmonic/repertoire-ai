package install

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DigestMatches reports whether location exists and whether its content digest
// is one of the expected lock digests. It accepts both the canonical digest and
// the legacy permission-sensitive digest written by older releases, so an
// installed copy recorded before the normalization is not reported modified.
// Missing paths are not an error.
func DigestMatches(location string, expected map[string]bool) (exists, matches bool, err error) {
	_, statErr := os.Lstat(location)
	if os.IsNotExist(statErr) {
		return false, false, nil
	}
	if statErr != nil {
		return false, false, statErr
	}
	digest, digestErr := Digest(location)
	if digestErr != nil {
		return true, false, digestErr
	}
	if expected[digest] {
		return true, true, nil
	}
	legacy, legacyErr := legacyDigest(location)
	if legacyErr != nil {
		return true, false, legacyErr
	}
	return true, expected[legacy], nil
}

// DigestFileMatches reports whether a single managed file exists and whether its
// content is the digest recorded for it. DigestMatches cannot serve here: it
// hashes with Digest, which walks the entries below a root, and a walk over a
// regular file skips the file itself and hashes nothing.
//
// Missing paths are not an error.
func DigestFileMatches(path, expected string) (exists, matches bool, err error) {
	_, statErr := os.Lstat(path)
	if os.IsNotExist(statErr) {
		return false, false, nil
	}
	if statErr != nil {
		return false, false, statErr
	}
	digest, digestErr := DigestFile(path)
	if digestErr != nil {
		return true, false, digestErr
	}
	return true, digest == expected, nil
}

// digestFileContent returns the content digest of a file held in memory,
// matching DigestFile for the same bytes written to disk. It hashes exactly what
// it is given: digestBytes, the markdown-artifact digest, trims surrounding
// whitespace first, which is the right comparison for a marked section and the
// wrong one for a file whose whole content is managed.
func digestFileContent(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// DigestSignatureFile is a detached signature over Digest. It lives in the
// skill directory and is left out of the hash so the signature can be checked
// against the digest of the skill it sits beside.
const DigestSignatureFile = "REPERTOIRE.digest.asc"

func Digest(root string) (string, error) {
	return digestWithMode(root, canonicalDigestMode)
}

// legacyDigest is the permission-sensitive calculation older releases wrote.
// It is kept only to compare an installed copy with a digest already recorded
// in a lock; new locks and signatures always use Digest.
func legacyDigest(root string) (string, error) {
	return digestWithMode(root, func(info fs.FileInfo) string {
		return info.Mode().String()
	})
}

func digestWithMode(root string, modeString func(fs.FileInfo) string) (string, error) {
	hash := sha256.New()
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if filepath.ToSlash(relative) == DigestSignatureFile {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("walk skill: %w", err)
	}
	sort.Strings(paths)
	for _, path := range paths {
		relative, _ := filepath.Rel(root, path)
		info, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		_, _ = io.WriteString(hash, filepath.ToSlash(relative)+"\x00"+modeString(info)+"\x00")
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := safeSymlinkTarget(root, path)
			if err != nil {
				return "", err
			}
			_, _ = io.WriteString(hash, target)
		} else if info.Mode().IsRegular() {
			// #nosec G304 -- path is walked from a caller-supplied root
			file, err := os.Open(path)
			if err != nil {
				return "", err
			}
			_, copyErr := io.Copy(hash, file)
			closeErr := file.Close()
			if copyErr != nil {
				return "", copyErr
			}
			if closeErr != nil {
				return "", closeErr
			}
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// canonicalDigestMode normalizes Git's only permission distinction, the owner
// execute bit, so one commit hashes the same under any umask and on every
// platform. The symlink value matches what Go reports for a symlink created
// under umask 022 on macOS, which is what existing locks and signatures carry.
// Windows does not carry an executable bit on its filesystem, so regular files
// there normalize to 0644; docs/concepts/targets-security.md records the limit.
func canonicalDigestMode(info fs.FileInfo) string {
	mode := info.Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		return (os.ModeSymlink | 0o755).String()
	case mode.IsDir():
		return (os.ModeDir | 0o755).String()
	case mode.IsRegular():
		if mode.Perm()&0o100 != 0 {
			return os.FileMode(0o755).String()
		}
		return os.FileMode(0o644).String()
	default:
		return mode.String()
	}
}

// digestMatchesLocked reports whether a root whose canonical digest is already
// known also matches a digest recorded in a lock. The legacy calculation is
// consulted only when the canonical value does not match.
func digestMatchesLocked(root, canonical, expected string) (bool, error) {
	if expected == "" {
		return false, nil
	}
	if canonical == expected {
		return true, nil
	}
	legacy, err := legacyDigest(root)
	if err != nil {
		return false, err
	}
	return legacy == expected, nil
}

func installedDigestMatches(root, expected string) (bool, error) {
	canonical, err := Digest(root)
	if err != nil {
		return false, err
	}
	return digestMatchesLocked(root, canonical, expected)
}

func DigestFile(path string) (string, error) {
	// #nosec G304 -- path is walked from a caller-supplied root
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func safeSymlinkTarget(root, path string) (string, error) {
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	resolved := target
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(path), resolved)
	}
	resolved = filepath.Clean(resolved)
	root = filepath.Clean(root)
	if resolved != root && !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
		return "", fmt.Errorf("symlink %s escapes the skill root", path)
	}
	return target, nil
}

func copyTree(source, destination string) error {
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer func() { _ = sourceRoot.Close() }()
	destinationRoot, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer func() { _ = destinationRoot.Close() }()

	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(source, path)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return destinationRoot.MkdirAll(relative, info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			if _, err := sourceRoot.Stat(relative); err != nil {
				return fmt.Errorf("unsafe symlink %s: %w", relative, err)
			}
			link, err := sourceRoot.Readlink(relative)
			if err != nil {
				return err
			}
			return destinationRoot.Symlink(link, relative)
		case info.Mode().IsRegular():
			input, err := sourceRoot.Open(relative)
			if err != nil {
				return err
			}
			output, err := destinationRoot.OpenFile(relative, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
			if err != nil {
				_ = input.Close()
				return err
			}
			_, copyErr := io.Copy(output, input)
			inputCloseErr := input.Close()
			closeErr := output.Close()
			if copyErr != nil {
				return copyErr
			}
			if inputCloseErr != nil {
				return inputCloseErr
			}
			return closeErr
		default:
			return fmt.Errorf("unsupported file type at %s", path)
		}
	})
}
