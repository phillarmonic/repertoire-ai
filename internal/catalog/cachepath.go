package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// cacheHashLength is the number of hex characters of the source digest that
// key a cache directory. Six bytes keeps names short while separating catalog
// sources that share a name.
const cacheHashLength = 12

// cachePath returns the cache directory for a catalog, keyed by its name and a
// short hash of its normalized source so two repositories registered under one
// name never share a clone.
func cachePath(cacheRoot string, source Source) string {
	return filepath.Join(cacheRoot, cacheDirName(source.Name, source.Registration.Source))
}

func cacheDirName(name, source string) string {
	return name + "-" + sourceHash(source)
}

func sourceHash(source string) string {
	sum := sha256.Sum256([]byte(NormalizeSource(source)))
	return hex.EncodeToString(sum[:cacheHashLength/2])
}

// cachedCatalogName recovers the registered catalog name from a cache
// directory entry. Hashed directories carry the catalog name before the hash;
// a legacy name-only directory is returned unchanged.
func cachedCatalogName(dirName, source string) string {
	if after, ok := strings.CutSuffix(dirName, "-"+sourceHash(source)); ok && after != "" {
		return after
	}
	return dirName
}

func hasGitDir(root string) (bool, error) {
	_, err := os.Stat(filepath.Join(root, ".git"))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// lookupCachedClone returns the cache directory holding the clone for source.
// A v1.13.0 name-only clone is reused only when its origin matches the
// requested source; a mismatched legacy clone is left untouched.
func (m *Manager) lookupCachedClone(source Source) (string, bool, error) {
	target := cachePath(m.CacheRoot, source)
	exists, err := hasGitDir(target)
	if err != nil || exists {
		return target, exists, err
	}
	if source.Name == "" {
		return target, false, nil
	}
	legacy := filepath.Join(m.CacheRoot, source.Name)
	exists, err = hasGitDir(legacy)
	if err != nil || !exists {
		return target, false, err
	}
	origin, originErr := gitOutput(legacy, "remote", "get-url", "origin")
	if originErr == nil && SameSource(origin, source.Registration.Source) {
		return legacy, true, nil
	}
	return target, false, nil
}
