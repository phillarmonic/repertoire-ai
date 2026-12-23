package catalog

import "strings"

// RefsMatch reports whether two catalog refs identify the same Git ref for
// source. An omitted ref tracks the remote default branch, so an empty ref and
// the branch name that origin/HEAD points at match. Each ref is resolved against
// an existing cached clone when one is available; without one, only equal ref
// text matches.
func (m *Manager) RefsMatch(source Source, left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == right {
		return true
	}
	if m == nil || strings.HasPrefix(left, "-") || strings.HasPrefix(right, "-") {
		return false
	}
	source.Registration.Source = NormalizeSource(source.Registration.Source)
	if IsLocal(source.Registration.Source) {
		return false
	}
	if _, overridden := m.OverrideFor(source); overridden {
		return false
	}
	root, cached, err := m.lookupCachedClone(source)
	if err != nil || !cached {
		return false
	}
	resolvedLeft, _, leftErr := resolveRef(root, left)
	resolvedRight, _, rightErr := resolveRef(root, right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return resolvedLeft == resolvedRight
}
