"""Exercise the real sync script against disposable, file-only Git remotes."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


PRODUCTION = "feature/iqtest"
VERSION = "backend/cmd/server/VERSION"
MARKER = ".github/iqtest/upstream-version"
WORKFLOW = ".github/workflows/backend-ci.yml"
APP = "backend/cmd/server/app.go"
PACKAGE = "frontend/package.json"
LOCK = "frontend/pnpm-lock.yaml"


def frontend_files(version):
    manifest = {"dependencies": {"vue-i18n": "^" + version}}
    lock = f"""lockfileVersion: '9.0'

importers:

  .:
    dependencies:
      vue-i18n:
        specifier: ^{version}
        version: {version}

packages:

  vue-i18n@{version}: {{}}

snapshots:

  vue-i18n@{version}: {{}}"""
    return {PACKAGE: json.dumps(manifest, indent=2), LOCK: lock}


class UpstreamSyncTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.upstream = root / "official"
        self.origin = root / "origin.git"
        self.work = root / "checkout"
        self.output = root / "output"
        self.summary = root / "summary"
        self.output.touch()
        self.summary.touch()

        # Ignore the caller's Git configuration and credentials. A missed URL
        # rewrite must fail locally instead of contacting the real repository.
        self.env = {
            "HOME": str(root),
            "PATH": str(root) + os.pathsep + os.environ["PATH"],
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_ALLOW_PROTOCOL": "file",
            "GIT_AUTHOR_NAME": "Fixture",
            "GIT_AUTHOR_EMAIL": "fixture@example.test",
            "GIT_COMMITTER_NAME": "Fixture",
            "GIT_COMMITTER_EMAIL": "fixture@example.test",
            "GITHUB_RUN_ID": "42",
            "GITHUB_RUN_ATTEMPT": "1",
            "GITHUB_OUTPUT": str(self.output),
            "GITHUB_STEP_SUMMARY": str(self.summary),
        }
        gh = root / "gh"
        gh.write_text(
            '#!/bin/sh\n'
            '[ "$1" = api ] && [ "$2" = repos/Wei-Shaw/sub2api/releases/latest ] || exit 2\n'
            'echo "$FAKE_RELEASE"\n'
        )
        gh.chmod(0o755)

        self.git(root, "init", "--bare", "-b", PRODUCTION, str(self.origin))
        self.git(root, "init", "-b", "main", str(self.upstream))
        self.release("v0.2.26")
        self.release("v0.2.27", {
            WORKFLOW: "name: Original", APP: "package main", **frontend_files("11.4.24"),
        })
        self.git(root, "clone", "--no-tags", str(self.upstream), str(self.work))
        self.git(self.work, "branch", "-m", PRODUCTION)
        self.git(self.work, "remote", "set-url", "origin", str(self.origin))
        self.git(self.work, "config", f"url.{self.upstream.as_uri()}.insteadOf",
                 "https://github.com/Wei-Shaw/sub2api.git")
        shutil.copytree(Path(__file__).resolve().parent, self.work / ".github/iqtest",
                        ignore=shutil.ignore_patterns("__pycache__"))
        self.commit(self.work, "Custom production", {
            MARKER: "v0.2.27", WORKFLOW: "name: Local CI", APP: "package custom",
            **frontend_files("11.4.26"),
        })
        self.production = self.git(self.work, "rev-parse", "HEAD")
        self.git(self.work, "push", "origin", PRODUCTION)

    def git(self, repo, *args):
        return subprocess.run(
            ["git", *args], cwd=repo, env=self.env, check=True,
            capture_output=True, text=True,
        ).stdout.strip()

    def commit(self, repo, message, files):
        for path, content in files.items():
            target = repo / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(content + "\n")
        self.git(repo, "add", ".")
        self.git(repo, "commit", "-m", message)

    def release(self, tag, files=None):
        self.commit(self.upstream, tag, {VERSION: tag[1:], **(files or {})})
        self.git(self.upstream, "tag", tag)

    def sync(self, tag, success=True):
        release = json.dumps({"tag_name": tag, "draft": False, "prerelease": False})
        result = subprocess.run(
            ["bash", ".github/iqtest/sync-upstream.sh"], cwd=self.work,
            env={**self.env, "FAKE_RELEASE": release}, timeout=30,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
        )
        self.assertEqual(result.returncode == 0, success, result.stdout + self.summary.read_text())
        self.assertEqual(self.git(self.origin, "rev-parse", PRODUCTION), self.production)
        self.assertEqual(self.git(self.work, "rev-parse", PRODUCTION), self.production)
        outputs = dict(line.split("=", 1) for line in self.output.read_text().splitlines())
        branches = self.git(self.origin, "for-each-ref", "--format=%(refname:short)", "refs/heads")
        if success and outputs.get("changed") == "true":
            self.assertCountEqual(branches.splitlines(), [PRODUCTION, outputs["branch"]])
        else:
            self.assertEqual(branches, PRODUCTION)
            self.assertNotEqual(outputs.get("changed"), "true")
        return outputs

    def test_current_release_is_a_noop(self):
        self.assertEqual(self.sync("v0.2.27").get("changed"), "false")

    def test_clean_release_publishes_only_a_candidate(self):
        self.release("v0.2.28")
        output = self.sync("v0.2.28")
        self.assertEqual(output["changed"], "true")
        self.assertEqual(self.git(self.origin, "rev-parse", output["branch"]), output["sha"])
        self.assertEqual(self.git(self.origin, "show", output["sha"] + ":" + MARKER), "v0.2.28")

    def test_candidate_merges_application_but_keeps_local_automation(self):
        self.release("v0.2.29", {
            WORKFLOW: "name: New upstream CI",
            ".github/workflows/new.yml": "name: New workflow",
            ".github/iqtest/official-only.txt": "not part of local automation",
            "frontend/new.ts": "export const added = true",
        })
        output = self.sync("v0.2.29")
        self.assertEqual(output["changed"], "true")
        self.assertTrue(output["branch"].startswith("automation/upstream-v0.2.29-"))
        candidate = self.git(self.origin, "rev-parse", "refs/heads/" + output["branch"])
        self.assertEqual(candidate, output["sha"])
        self.assertEqual(self.git(self.origin, "rev-parse", candidate + "^1"), self.production)
        self.assertEqual(self.git(self.origin, "rev-parse", candidate + "^2"),
                         self.git(self.upstream, "rev-parse", "v0.2.29"))
        self.assertEqual(self.git(self.origin, "show", f"{candidate}:{MARKER}"), "v0.2.29")
        self.assertEqual(self.git(self.origin, "show", f"{candidate}:{VERSION}"), "0.2.29")
        self.assertEqual(self.git(self.origin, "show", f"{candidate}:frontend/new.ts"),
                         "export const added = true")
        self.assertEqual(self.git(self.origin, "show", f"{candidate}:{APP}"), "package custom")
        automation_changes = self.git(self.origin, "diff", "--name-only", self.production, candidate,
                                      "--", ".github/workflows", ".github/iqtest")
        self.assertEqual(automation_changes, MARKER)

    def assert_patch_merge(self, upstream_version, expected_version):
        self.release("v0.2.29", frontend_files(upstream_version))
        output = self.sync("v0.2.29")
        self.assertEqual(output["changed"], "true")
        candidate = self.git(self.origin, "rev-parse", output["branch"])
        expected = frontend_files(expected_version)
        manifest = self.git(self.origin, "show", f"{candidate}:{PACKAGE}")
        self.assertEqual(json.loads(manifest), json.loads(expected[PACKAGE]))
        self.assertEqual(self.git(self.origin, "show", f"{candidate}:{LOCK}"), expected[LOCK])

    def test_keeps_newer_local_dependency_patch_and_lock(self):
        self.assert_patch_merge("11.4.25", "11.4.26")

    def test_accepts_newer_upstream_dependency_patch_and_lock(self):
        self.assert_patch_merge("11.4.27", "11.4.27")

    def test_manifest_lock_mismatch_stops(self):
        files = frontend_files("11.4.27")
        files[LOCK] = frontend_files("11.4.28")[LOCK]
        self.release("v0.2.29", files)
        self.sync("v0.2.29", success=False)

    def test_dependency_conflict_with_unrelated_change_stops(self):
        files = frontend_files("11.4.27")
        manifest = json.loads(files[PACKAGE])
        manifest["dependencies"]["unrelated"] = "^1.2.3"
        files[PACKAGE] = json.dumps(manifest, indent=2)
        files[LOCK] = files[LOCK].replace(
            "      vue-i18n:", "      unrelated:\n        specifier: ^1.2.3\n        version: 1.2.3\n      vue-i18n:"
        ).replace("  vue-i18n@", "  unrelated@1.2.3: {}\n\n  vue-i18n@")
        self.release("v0.2.29", files)
        self.sync("v0.2.29", success=False)

    def test_dependency_conflict_with_unrelated_lock_settings_stops(self):
        files = frontend_files("11.4.27")
        files[LOCK] = files[LOCK].replace("importers:", "settings:\n  autoInstallPeers: false\n\nimporters:")
        self.release("v0.2.29", files)
        self.sync("v0.2.29", success=False)

    def test_application_conflict_aborts_before_publishing(self):
        self.release("v0.2.29", {APP: "package upstream", WORKFLOW: "name: New upstream CI"})
        self.sync("v0.2.29", success=False)
        self.assertIn(APP, self.summary.read_text())
        self.assertEqual(self.git(self.work, "status", "--porcelain"), "")
        self.assertEqual(self.git(self.work, "rev-parse", "HEAD"), self.production)

    def test_downgrade_is_rejected(self):
        self.sync("v0.2.26", success=False)


if __name__ == "__main__":
    unittest.main()
