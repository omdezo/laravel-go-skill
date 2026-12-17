#!/usr/bin/env python3
"""Re-download the Laravel for Go docs from laravel.com into skills/laravel-go/docs.

Usage: python3 scripts/update-docs.py
No dependencies. Pages that laravel.com serves as section indexes are replaced
with their full text (<page>/full.md).
"""
import os
import re
import shutil
import urllib.request

BASE = "https://laravel.com"
ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "skills", "laravel-go", "docs")


def fetch(path: str) -> str:
    req = urllib.request.Request(BASE + path, headers={"User-Agent": "laravel-go-skill-docs-sync"})
    with urllib.request.urlopen(req, timeout=60) as res:
        return res.read().decode("utf-8")


def slugify(text: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")


def main() -> None:
    toc = fetch("/go/docs.md")
    tmp = ROOT + ".new"
    shutil.rmtree(tmp, ignore_errors=True)
    os.makedirs(tmp)
    with open(os.path.join(tmp, "00-index.md"), "w") as f:
        f.write(toc)

    section, s_i, p_i, count = None, 0, 0, 0
    for line in toc.splitlines():
        if m := re.match(r"## (.+)", line):
            s_i, p_i = s_i + 1, 0
            section = f"{s_i:02d}-{slugify(m.group(1))}"
            os.makedirs(os.path.join(tmp, section), exist_ok=True)
            continue
        m = re.match(r"- \[(.+?)\]\((/go/docs/[^/]+/([^)]+)\.md)\)", line)
        if not (m and section):
            continue
        p_i += 1
        body = fetch(m.group(2))
        if full := re.search(r"\((/go/docs/[a-z-]+/full\.md)\)", body):
            body = fetch(full.group(1))
        with open(os.path.join(tmp, section, f"{p_i:02d}-{m.group(3)}.md"), "w") as f:
            f.write(body)
        count += 1
        print(f"{section}/{p_i:02d}-{m.group(3)}.md")

    upgrade = os.path.join(ROOT, "01-getting-started", "07-upgrade-guide.md")
    if os.path.exists(upgrade):
        shutil.copy(upgrade, os.path.join(tmp, "01-getting-started", "07-upgrade-guide.md"))

    shutil.rmtree(ROOT, ignore_errors=True)
    os.rename(tmp, ROOT)
    print(f"\n{count} pages written to {os.path.normpath(ROOT)}")


if __name__ == "__main__":
    main()
