## Summary

Describe the problem and why this change fixes it.

## Checks

- [ ] `xdrun ci` passes.
- [ ] New or changed tests isolate user configuration in temporary directories and clear host relocation variables so no real home directory is touched.
- [ ] `CHANGELOG.md` and `docs/changelog.md` are updated when behavior, CLI flags, targets, or the workflow change.
- [ ] No API keys, bearer tokens, credentials, or contents of real home directory files are included.
