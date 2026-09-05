# Agent operating contract

This is the shared rules, protocol, canonical-data, and research repository.

Start every session by reading `README.md`, `docs/status/current.yaml`, and the selected task files. Then run:

```bash
python3 scripts/check_repo.py
git status --short --branch
```

Never convert an inference into an original fact. Keep historical facts, high-confidence reconstruction, and playable project reconstruction physically separate. Every historical claim must reference `research/catalog/provenance.yaml`. Runtime code must never read `research/catalog/`.

The domain package must remain pure and deterministic: no filesystem, network, DOM, Electron, or server dependency. Protocol changes must be versioned and backward compatibility must be stated explicitly.

Before stopping, run `pnpm check`, update `docs/status/current.yaml`, and commit implementation, tests, and data/decision changes together.
