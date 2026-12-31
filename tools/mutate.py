#!/usr/bin/env python3
"""Breaks the code on purpose, and says which breaks no test notices.

    tools/mutate.py breaks.toml

The file lists them. "old" must occur exactly once in "file":

    [[break]]
    file = "internal/secure/secure.go"
    old = "address.IP.IsLoopback()"
    new = "true"
    packages = "./internal/secure ./internal/mysql"
    run = "Local|Elsewhere"     # which tests, as for go test -run; all if left out

It works on copies, so the repository stays as it is. The tests have to pass before:
otherwise "caught" means nothing, so that is checked first. Tests that never end count as
caught, but only after a while, so choose few of them with "run".
"""

import pathlib
import subprocess
import sys
import tempfile
import tomllib
from concurrent.futures import ThreadPoolExecutor

ROOT = pathlib.Path(__file__).resolve().parent.parent
WORKERS = 4
PATIENCE = "40s"  # for the tests of one package
LEFT_OUT = [".git", "build", "dist"]


def test(folder, packages, run):
    command = ["go", "test", "-count=1", "-timeout", PATIENCE, "-run", run, *packages.split()]
    return subprocess.run(command, cwd=folder, capture_output=True, text=True, errors="replace")


def outcome(folder, change):
    path = pathlib.Path(folder, change["file"])
    text = path.read_text()
    found = text.count(change["old"])
    if found != 1:
        return f"FOUND {found} TIMES"
    path.write_text(text.replace(change["old"], change["new"]))
    try:
        result = test(folder, change["packages"], change.get("run", ""))
    finally:
        path.write_text(text)
    if result.returncode == 0:
        return "SURVIVED"
    return "DOESN'T BUILD" if "[build failed]" in result.stdout else "caught"


def work(changes):
    with tempfile.TemporaryDirectory(prefix="nvsql-mutate-") as folder:
        left_out = [f"--exclude=/{name}" for name in LEFT_OUT]
        subprocess.run(["rsync", "-a", *left_out, f"{ROOT}/", folder], check=True)
        return [report(number, outcome(folder, change), change) for number, change in changes]


def report(number, what, change):
    print(f"{number:3} {what:14} {change['file']}: {' '.join(change['old'].split())[:70]}", flush=True)
    return what


def main(path):
    changes = list(enumerate(tomllib.loads(pathlib.Path(path).read_text())["break"]))
    suites = sorted({(change["packages"], change.get("run", "")) for _, change in changes})
    with ThreadPoolExecutor(WORKERS) as pool:
        for suite, before in zip(suites, pool.map(lambda suite: test(ROOT, *suite), suites)):
            if before.returncode != 0:
                sys.exit(f"These tests fail already: {' '.join(suite)}\n{(before.stdout + before.stderr)[:2000]}")
        results = sum(pool.map(work, [changes[i::WORKERS] for i in range(WORKERS)]), [])
    sys.exit(any(what != "caught" for what in results))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    main(sys.argv[1])
