#!/usr/bin/env python3
"""Classify a complete git diff; unknown paths always require the full suite."""

import os
import subprocess
import sys


def docs_only(paths):
    return bool(paths) and all(
        path in ("README.md", "CONTRIBUTING.md", "AGENTS.md")
        or (path.startswith(("docs/", "notes/")) and path.endswith(".md"))
        for path in paths
    )


def release_only(paths):
    """Whether a merge group adds only what release-please writes."""
    return ".release-please-manifest.json" in paths and set(paths) <= {
        ".release-please-manifest.json", "CHANGELOG.md"}


def main():
    base, head, event = sys.argv[1:]
    # No rename detection: moving code into docs must include the deleted code.
    result = subprocess.check_output(
        ["git", "diff", "--no-renames", "--name-only", "-z", base, head, "--"]
    )
    paths = result.decode("utf-8", errors="surrogateescape").split("\0")[:-1]
    # A pull request may skip for prose, since the merge queue then runs all.
    # The merge queue may skip only for a release: its parent passed the full
    # suite, and so did the release PR.
    skip = release_only if event == "merge_group" else docs_only
    full = not skip(paths)
    print(f"{len(paths)} changed paths; full suite: {full}")
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        output.write(f"full={str(full).lower()}\n")


if __name__ == "__main__":
    main()
