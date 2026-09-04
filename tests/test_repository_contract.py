from __future__ import annotations

import importlib.util
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location(
    "check_repo", ROOT / "scripts/check_repo.py"
)
assert SPEC and SPEC.loader
CHECK_REPO = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECK_REPO)


class RepositoryContractTests(unittest.TestCase):
    def test_repository_contract(self) -> None:
        self.assertEqual(CHECK_REPO.main(), 0)

    def test_provenance_layers_do_not_overlap(self) -> None:
        layers = list(CHECK_REPO.LAYER_PROVENANCE.values())
        for index, left in enumerate(layers):
            for right in layers[index + 1 :]:
                self.assertFalse(left & right)

    def test_canonical_data_contract(self) -> None:
        errors: list[str] = []
        parsed = CHECK_REPO.check_yaml(errors)
        CHECK_REPO.check_canonical_data(parsed, errors)
        self.assertEqual(errors, [])

    def test_runtime_cannot_read_research_catalog(self) -> None:
        errors: list[str] = []
        CHECK_REPO.check_runtime_catalog_boundary(errors)
        self.assertEqual(errors, [])

    def test_architecture_contract(self) -> None:
        errors: list[str] = []
        CHECK_REPO.check_architecture(errors)
        self.assertEqual(errors, [])

    def test_unknown_detection_is_recursive(self) -> None:
        self.assertTrue(CHECK_REPO.contains_unknown({"nested": [1, None]}))
        self.assertTrue(CHECK_REPO.contains_unknown(["known", "unknown"]))
        self.assertFalse(CHECK_REPO.contains_unknown({"known": [0, False, ""]}))

    def test_every_canonical_layer_has_data(self) -> None:
        for layer in CHECK_REPO.LAYER_PROVENANCE:
            files = list((ROOT / "data" / layer).glob("*.yaml"))
            self.assertTrue(files, layer)


if __name__ == "__main__":
    unittest.main()
