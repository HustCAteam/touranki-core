#!/usr/bin/env python3
"""Validate the repository's cross-agent handoff contract."""

from __future__ import annotations

import re
import sys
import json
from datetime import date
from pathlib import Path
from typing import Any, Iterable

try:
    import yaml
except ImportError:  # pragma: no cover - exercised only in a bare environment
    yaml = None


ROOT = Path(__file__).resolve().parents[1]

REQUIRED_PATHS = (
    "README.md",
    "AGENTS.md",
    "docs/WORKFLOW.md",
    "docs/BACKLOG.md",
    "docs/DECISIONS.md",
    "docs/status/current.yaml",
    "research/catalog/provenance.yaml",
    "schemas/historical.schema.yaml",
    "schemas/reconstruction.schema.yaml",
    "schemas/playable.schema.yaml",
    "data/historical",
    "data/reconstruction",
    "data/playable",
    "research/catalog/rules.yaml",
    "spec/reconstruction",
    "spec/engine/effect-schema.yaml",
    "assets/inbox/README.md",
    "assets/inbox/IMPORTS.md",
    "package.json",
    "pnpm-workspace.yaml",
    "tsconfig.base.json",
    "packages/domain/src/index.ts",
    "packages/protocol/src/index.ts",
    "apps/server/src/index.ts",
    "apps/web/src/App.tsx",
    "apps/desktop/main.cjs",
    "apps/desktop/preload.cjs",
)

LAYER_PROVENANCE = {
    "historical": {"original_confirmed", "original_secondary"},
    "reconstruction": {"shadow_hunters_reconstruction"},
    "playable": {"project_reconstruction"},
}

MARKDOWN_LINK = re.compile(r"(?<!!)\[[^]]+\]\(([^)]+)\)")
BACKLOG_ROW = re.compile(
    r"^\|\s*([A-Z]+-\d{3})\s*\|\s*(ready|in_progress|blocked|done)\s*\|",
    re.MULTILINE,
)
ENTRY_ID = re.compile(r"^(fact|recon|playable)\.[a-z0-9._-]+$")
PATH_ID = re.compile(r"^[a-z][a-z0-9._-]+$")
HISTORICAL_SCOPES = {
    "official_primary",
    "cross_source_confirmation",
    "contemporary_secondary",
    "search_index_excerpt",
}
ENTRY_KEYS = {
    "historical": {
        "id",
        "subject",
        "field",
        "value",
        "provenance",
        "sources",
        "evidence_scope",
        "note",
    },
    "reconstruction": {
        "id",
        "subject",
        "field",
        "value",
        "provenance",
        "basis",
        "note",
    },
    "playable": {
        "id",
        "subject",
        "field",
        "value",
        "provenance",
        "disclosure",
        "rationale",
        "legacy_id",
        "note",
    },
}


def yaml_files() -> Iterable[Path]:
    for parent in ("research", "data", "schemas", "spec", "docs/status"):
        yield from sorted((ROOT / parent).rglob("*.yaml"))
        yield from sorted((ROOT / parent).rglob("*.yml"))


def markdown_files() -> Iterable[Path]:
    excluded_parts = {".git", "node_modules", "dist", "out", ".vite"}
    for path in sorted(ROOT.rglob("*.md")):
        if not excluded_parts.intersection(path.parts) and "assets/inbox" not in path.as_posix():
            yield path
    yield ROOT / "assets/inbox/README.md"
    yield ROOT / "assets/inbox/IMPORTS.md"


def scalar_provenance(node: Any) -> Iterable[str]:
    if isinstance(node, dict):
        for key, value in node.items():
            if key == "provenance":
                if isinstance(value, str):
                    yield value
                elif isinstance(value, dict):
                    yield from _strings(value)
            yield from scalar_provenance(value)
    elif isinstance(node, list):
        for item in node:
            yield from scalar_provenance(item)


def _strings(node: Any) -> Iterable[str]:
    if isinstance(node, str):
        yield node
    elif isinstance(node, dict):
        for value in node.values():
            yield from _strings(value)
    elif isinstance(node, list):
        for value in node:
            yield from _strings(value)


def check_required(errors: list[str]) -> None:
    for relative in REQUIRED_PATHS:
        if not (ROOT / relative).exists():
            errors.append(f"missing required path: {relative}")


def load_yaml(path: Path, errors: list[str]) -> Any:
    if yaml is None:
        errors.append("PyYAML is required: install PyYAML>=6,<7")
        return None
    try:
        return yaml.safe_load(path.read_text(encoding="utf-8"))
    except Exception as exc:  # yaml exposes several parser exception types
        errors.append(f"invalid YAML {path.relative_to(ROOT)}: {exc}")
        return None


def check_yaml(errors: list[str]) -> dict[Path, Any]:
    parsed: dict[Path, Any] = {}
    for path in yaml_files():
        parsed[path] = load_yaml(path, errors)

    status_path = ROOT / "docs/status/current.yaml"
    status = parsed.get(status_path)
    if isinstance(status, dict):
        if status.get("schema_version") != 1:
            errors.append("docs/status/current.yaml schema_version must be 1")
        focus = status.get("current_focus")
        if not isinstance(focus, dict) or not focus.get("task_id"):
            errors.append("current status must name current_focus.task_id")
        if not isinstance(status.get("known_limits"), list):
            errors.append("current status must list known_limits")
        try:
            date.fromisoformat(status.get("updated_at", ""))
        except (TypeError, ValueError):
            errors.append("current status updated_at must be an ISO date")

    for layer, allowed in LAYER_PROVENANCE.items():
        layer_root = ROOT / "data" / layer
        for path in sorted(layer_root.rglob("*.yaml")):
            data = parsed.get(path)
            for value in scalar_provenance(data):
                if value not in allowed:
                    rel = path.relative_to(ROOT)
                    errors.append(
                        f"{rel}: provenance {value!r} is not allowed in {layer}"
                    )
    return parsed


def contains_unknown(node: Any) -> bool:
    if node is None or node == "unknown":
        return True
    if isinstance(node, dict):
        return any(contains_unknown(value) for value in node.values())
    if isinstance(node, list):
        return any(contains_unknown(value) for value in node)
    return False


def check_canonical_data(parsed: dict[Path, Any], errors: list[str]) -> None:
    provenance = parsed.get(ROOT / "research/catalog/provenance.yaml")
    registered_sources = set()
    if isinstance(provenance, dict) and isinstance(provenance.get("sources"), dict):
        registered_sources = set(provenance["sources"])
    else:
        errors.append("research/catalog/provenance.yaml must contain a sources map")

    all_ids: set[str] = set()
    historical_ids: set[str] = set()
    reconstruction_claim_refs: list[tuple[Path, str, str]] = []
    dataset_ids: set[str] = set()
    dataset_keys = {"schema_version", "schema", "layer", "dataset_id", "entries"}

    for layer, allowed_provenance in LAYER_PROVENANCE.items():
        layer_files = sorted((ROOT / "data" / layer).glob("*.yaml"))
        if not layer_files:
            errors.append(f"data/{layer} must contain at least one canonical dataset")
        for path in layer_files:
            relative = path.relative_to(ROOT)
            data = parsed.get(path)
            if not isinstance(data, dict):
                errors.append(f"{relative}: canonical dataset must be a map")
                continue
            extra_dataset_keys = set(data) - dataset_keys
            missing_dataset_keys = dataset_keys - set(data)
            if extra_dataset_keys:
                errors.append(
                    f"{relative}: unsupported dataset keys: {sorted(extra_dataset_keys)}"
                )
            if missing_dataset_keys:
                errors.append(
                    f"{relative}: missing dataset keys: {sorted(missing_dataset_keys)}"
                )
            if data.get("schema_version") != 1:
                errors.append(f"{relative}: schema_version must be 1")
            if data.get("layer") != layer:
                errors.append(f"{relative}: layer must be {layer!r}")

            dataset_id = data.get("dataset_id")
            if not isinstance(dataset_id, str) or not PATH_ID.fullmatch(dataset_id):
                errors.append(f"{relative}: invalid dataset_id {dataset_id!r}")
            elif dataset_id in dataset_ids:
                errors.append(f"{relative}: duplicate dataset_id {dataset_id!r}")
            else:
                dataset_ids.add(dataset_id)

            schema_ref = data.get("schema")
            expected_schema = (ROOT / "schemas" / f"{layer}.schema.yaml").resolve()
            actual_schema = (
                (path.parent / schema_ref).resolve()
                if isinstance(schema_ref, str)
                else None
            )
            if actual_schema != expected_schema or not expected_schema.exists():
                errors.append(f"{relative}: schema reference does not resolve")

            entries = data.get("entries")
            if not isinstance(entries, list) or not entries:
                errors.append(f"{relative}: entries must be a non-empty list")
                continue

            for index, entry in enumerate(entries):
                label = f"{relative}: entries[{index}]"
                if not isinstance(entry, dict):
                    errors.append(f"{label} must be a map")
                    continue
                extra = set(entry) - ENTRY_KEYS[layer]
                if extra:
                    errors.append(f"{label} has unsupported keys: {sorted(extra)}")

                entry_id = entry.get("id")
                expected_prefix = {
                    "historical": "fact.",
                    "reconstruction": "recon.",
                    "playable": "playable.",
                }[layer]
                if not isinstance(entry_id, str) or not ENTRY_ID.fullmatch(entry_id):
                    errors.append(f"{label} has invalid id {entry_id!r}")
                elif not entry_id.startswith(expected_prefix):
                    errors.append(f"{label} id must start with {expected_prefix!r}")
                elif entry_id in all_ids:
                    errors.append(f"{label} duplicates id {entry_id!r}")
                else:
                    all_ids.add(entry_id)
                    if layer == "historical":
                        historical_ids.add(entry_id)

                for key in ("subject", "field"):
                    value = entry.get(key)
                    if not isinstance(value, str) or not PATH_ID.fullmatch(value):
                        errors.append(f"{label} has invalid {key} {value!r}")
                if "value" not in entry:
                    errors.append(f"{label} is missing value")
                elif contains_unknown(entry.get("value")):
                    errors.append(
                        f"{label} cannot place null/unknown in canonical data; "
                        "keep the gap in research/open-questions.yaml"
                    )
                if entry.get("provenance") not in allowed_provenance:
                    errors.append(f"{label} has wrong provenance")

                if layer == "historical":
                    sources = entry.get("sources")
                    if not isinstance(sources, list) or not sources:
                        errors.append(f"{label} must list at least one source")
                    else:
                        for source in sources:
                            if source not in registered_sources:
                                errors.append(f"{label} uses unknown source {source!r}")
                    if entry.get("evidence_scope") not in HISTORICAL_SCOPES:
                        errors.append(f"{label} has invalid evidence_scope")
                    confirmed_scopes = {"official_primary", "cross_source_confirmation"}
                    secondary_scopes = {"contemporary_secondary", "search_index_excerpt"}
                    provenance_value = entry.get("provenance")
                    evidence_scope = entry.get("evidence_scope")
                    if provenance_value == "original_confirmed" and evidence_scope not in confirmed_scopes:
                        errors.append(f"{label} confirmed fact has secondary evidence_scope")
                    if provenance_value == "original_secondary" and evidence_scope not in secondary_scopes:
                        errors.append(f"{label} secondary fact has confirmed evidence_scope")

                elif layer == "reconstruction":
                    basis = entry.get("basis")
                    if not isinstance(basis, dict):
                        errors.append(f"{label} must contain basis")
                    else:
                        sources = basis.get("sources")
                        if not isinstance(sources, list) or not sources:
                            errors.append(f"{label} basis must list sources")
                        else:
                            for source in sources:
                                if source not in registered_sources:
                                    errors.append(f"{label} uses unknown basis source {source!r}")
                        claims = basis.get("historical_claims")
                        if not isinstance(claims, list) or not claims:
                            errors.append(f"{label} basis must list historical_claims")
                        else:
                            for claim in claims:
                                reconstruction_claim_refs.append((path, label, claim))
                        if not isinstance(basis.get("rationale"), str):
                            errors.append(f"{label} basis must explain its rationale")

                elif layer == "playable":
                    if entry.get("disclosure") != "playable_project_reconstruction":
                        errors.append(f"{label} must disclose playable reconstruction")
                    if not isinstance(entry.get("rationale"), str):
                        errors.append(f"{label} must explain its rationale")

    for path, label, claim in reconstruction_claim_refs:
        if claim not in historical_ids:
            errors.append(
                f"{path.relative_to(ROOT)}: {label} references missing fact {claim!r}"
            )


def check_runtime_catalog_boundary(errors: list[str]) -> None:
    runtime_roots = ("src", "apps", "packages", "server", "client")
    text_suffixes = {".py", ".js", ".jsx", ".ts", ".tsx", ".json", ".yaml", ".yml"}
    for root_name in runtime_roots:
        root = ROOT / root_name
        if not root.exists():
            continue
        for path in root.rglob("*"):
            if not path.is_file() or path.suffix not in text_suffixes:
                continue
            text = path.read_text(encoding="utf-8", errors="replace")
            if "research/catalog" in text or "research\\catalog" in text:
                errors.append(
                    f"runtime file reads non-canonical catalog: {path.relative_to(ROOT)}"
                )


def read_json(relative: str, errors: list[str]) -> dict[str, Any]:
    path = ROOT / relative
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        errors.append(f"invalid JSON {relative}: {exc}")
        return {}
    if not isinstance(value, dict):
        errors.append(f"{relative} must contain a JSON object")
        return {}
    return value


def package_dependencies(package: dict[str, Any]) -> set[str]:
    result: set[str] = set()
    for key in ("dependencies", "devDependencies", "peerDependencies"):
        values = package.get(key, {})
        if isinstance(values, dict):
            result.update(values)
    return result


def check_architecture(errors: list[str]) -> None:
    manifests = {
        name: read_json(path, errors)
        for name, path in {
            "domain": "packages/domain/package.json",
            "protocol": "packages/protocol/package.json",
            "server": "apps/server/package.json",
            "web": "apps/web/package.json",
            "desktop": "apps/desktop/package.json",
        }.items()
    }
    expected_names = {
        "domain": "@touranki/domain",
        "protocol": "@touranki/protocol",
        "server": "@touranki/server",
        "web": "@touranki/web",
        "desktop": "@touranki/desktop",
    }
    for key, expected in expected_names.items():
        if manifests[key].get("name") != expected:
            errors.append(f"{key} package name must be {expected!r}")

    deps = {key: package_dependencies(value) for key, value in manifests.items()}
    forbidden_dependencies = {
        "domain": {"electron", "@touranki/protocol", "@touranki/server", "react"},
        "protocol": {"electron", "@touranki/domain", "@touranki/server", "react"},
        "web": {"electron", "@touranki/domain", "@touranki/server"},
        "desktop": {"@touranki/domain", "@touranki/server"},
    }
    for package_name, forbidden in forbidden_dependencies.items():
        found = deps[package_name] & forbidden
        if found:
            errors.append(
                f"{package_name} package violates dependency direction: {sorted(found)}"
            )

    package_source_rules = {
        "packages/domain/src": (
            "electron",
            "window.",
            "document.",
            "fetch(",
            "node:",
            "@touranki/protocol",
        ),
        "packages/protocol/src": (
            "electron",
            "window.",
            "document.",
            "fetch(",
            "node:",
            "@touranki/domain",
        ),
    }
    for relative_root, forbidden_tokens in package_source_rules.items():
        for path in sorted((ROOT / relative_root).rglob("*.ts")):
            if path.name.endswith(".test.ts"):
                continue
            text = path.read_text(encoding="utf-8")
            relative = path.relative_to(ROOT)
            for token in forbidden_tokens:
                if token in text:
                    errors.append(
                        f"{relative} contains forbidden architecture token {token!r}"
                    )

    source_rules = {
        "apps/web/src/App.tsx": ('from "electron"', 'from "@touranki/domain"'),
        "apps/server/src/index.ts": ("apps/web", "apps/desktop", 'from "electron"'),
    }
    for relative, forbidden_tokens in source_rules.items():
        text = (ROOT / relative).read_text(encoding="utf-8")
        for token in forbidden_tokens:
            if token in text:
                errors.append(f"{relative} contains forbidden architecture token {token!r}")

    desktop_main = (ROOT / "apps/desktop/main.cjs").read_text(encoding="utf-8")
    security_markers = (
        "contextIsolation: true",
        "nodeIntegration: false",
        "sandbox: true",
        "webSecurity: true",
        "setPermissionRequestHandler",
        "setWindowOpenHandler",
    )
    for marker in security_markers:
        if marker not in desktop_main:
            errors.append(f"Electron security marker missing: {marker}")
    preload = (ROOT / "apps/desktop/preload.cjs").read_text(encoding="utf-8")
    for forbidden in ("ipcRenderer", "shell.openExternal", "child_process"):
        if forbidden in preload:
            errors.append(f"Electron preload exposes forbidden capability: {forbidden}")


def check_status_backlog(parsed: dict[Path, Any], errors: list[str]) -> None:
    backlog = (ROOT / "docs/BACKLOG.md").read_text(encoding="utf-8")
    rows = dict(BACKLOG_ROW.findall(backlog))
    status = parsed.get(ROOT / "docs/status/current.yaml")
    if not isinstance(status, dict):
        return
    focus = status.get("current_focus")
    if not isinstance(focus, dict):
        return
    task_id = focus.get("task_id")
    task_status = focus.get("status")
    if task_id not in rows:
        errors.append(f"current task {task_id!r} is missing from docs/BACKLOG.md")
    elif rows[task_id] != task_status:
        errors.append(
            f"current task status mismatch: current.yaml={task_status!r}, "
            f"BACKLOG.md={rows[task_id]!r}"
        )
    in_progress = [task for task, value in rows.items() if value == "in_progress"]
    if len(in_progress) > 1:
        errors.append(f"multiple in_progress tasks: {', '.join(in_progress)}")


def check_markdown_links(errors: list[str]) -> None:
    seen: set[Path] = set()
    for path in markdown_files():
        if path in seen or not path.exists():
            continue
        seen.add(path)
        text = path.read_text(encoding="utf-8")
        for raw_target in MARKDOWN_LINK.findall(text):
            target = raw_target.split("#", 1)[0].strip()
            if not target or "://" in target or target.startswith(("#", "/")):
                continue
            if target.startswith("<") and target.endswith(">"):
                target = target[1:-1]
            resolved = (path.parent / target).resolve()
            if not resolved.exists():
                errors.append(
                    f"broken link in {path.relative_to(ROOT)}: {raw_target}"
                )


def check_root_shape(errors: list[str]) -> None:
    obsolete = sorted(ROOT.glob("[0-9][0-9]_*.md")) + sorted(
        ROOT.glob("[0-9][0-9]_*.yaml")
    )
    for path in obsolete:
        errors.append(f"numbered bootstrap file must not remain at root: {path.name}")


def main() -> int:
    errors: list[str] = []
    check_required(errors)
    parsed = check_yaml(errors)
    check_canonical_data(parsed, errors)
    check_runtime_catalog_boundary(errors)
    check_architecture(errors)
    check_status_backlog(parsed, errors)
    check_markdown_links(errors)
    check_root_shape(errors)

    if errors:
        print("Repository contract: FAIL")
        for error in errors:
            print(f"- {error}")
        return 1

    print("Repository contract: PASS")
    print("- required handoff paths present")
    print("- YAML parsed and canonical provenance boundaries respected")
    print("- canonical entries, source references, and schema references validated")
    print("- runtime code does not reference the research catalog")
    print("- frontend/backend/Electron dependency boundaries validated")
    print("- current task agrees with the backlog")
    print("- relative Markdown links resolved")
    print("- numbered bootstrap files removed from repository root")
    print("Note: this is a static repository check, not playable-game evidence.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
