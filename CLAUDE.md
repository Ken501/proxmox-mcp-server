# CLAUDE.md

Rules for working on this repository.

- `internal/api/schema.json.gz` and `docs/reference/api-calls.md` are generated: change
  `hack/genapi` and run it, never edit them.
- A call that isn't sorted into a mode needs `admin`. Loosening a call's mode or its
  confirmation needs a reason in the pull request.
- Changes to tools, flags or chart values update the docs in the same pull request.
- The commands in `docs/setups` and `test/e2e/setup.sh` stay the same.
- Docs describe what the code does, and say plainly what isn't tested.
- Bash only in workflow steps. `.github/workflows/release.yml` is shared with other
  repositories and stays byte-for-byte identical; don't edit it here.
- Every pull request gets exactly one label: `release:major`, `release:minor`,
  `release:patch` or `release:skip`.
- Never mention private infrastructure in code, docs, commits or pull requests; examples use
  `example.com`, `pve1` and `vmbr0`.
