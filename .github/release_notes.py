"""Keep multilingual GitHub release notes within the API body limit."""

import os
import re
import sys
from pathlib import Path


def render(notes, repository, tag):
    if len(notes) <= 120_000:
        return notes
    link = f"https://github.com/{repository}/blob/{tag}/GH_RELEASE.md"
    parts = notes.split("\n---\n")
    labels = [
        "Full release history",
        "Полная история выпусков",
        "完整版本历史",
    ]
    for keep in (10, 5, 1):
        sections = []
        for i, part in enumerate(parts):
            headings = list(re.finditer(r"^## [0-9]+\.[0-9]+\.[0-9]+\s*$", part, re.M))
            if len(headings) > keep:
                label = labels[i] if i < len(labels) else labels[0]
                part = part[:headings[keep].start()].rstrip() + f"\n\n[{label}]({link})\n"
            sections.append(part)
        compact = "\n---\n".join(sections)
        if len(compact) <= 120_000:
            return compact
    return f"[Full release notes · Описание выпуска · 版本说明]({link})\n"


if __name__ == "__main__":
    notes = Path("GH_RELEASE.md").read_text(encoding="utf-8")
    sys.stdout.write(render(notes, os.environ["GITHUB_REPOSITORY"], sys.argv[1]))
