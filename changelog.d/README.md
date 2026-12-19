# Changelog fragments

Each pull request with a user-visible change adds a kebab-case Markdown file here, such as `tap-to-walk.md`, instead of editing `CHANGELOG.md`. Releasing rewrites `CHANGELOG.md` from the fragments and deletes them.

```markdown
### Fixed

- Keep the music volume after a restart. (#12 by @alice)
```

- Use only the Keep a Changelog headings `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` and `### Security`.
- Write one short sentence per bullet, starting with a verb, of at most 120 characters before its references.
- Record only what a player notices, and credit each pull request's author.
