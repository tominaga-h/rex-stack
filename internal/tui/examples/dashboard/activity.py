"""Prints a repository's recent activity as JSON, for the dashboard example.

    python3 activity.py [REPO] [DAYS]

REPO is the repository's folder, by default the one this file is in. DAYS is
how far back to look, 30 by default.
"""
import collections
import datetime
import json
import os
import subprocess
import sys

repo = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__))
days = int(sys.argv[2]) if len(sys.argv) > 2 else 30
log = subprocess.run(
    ["git", "-C", repo, "log", f"--since={days} days ago", "--no-merges", "--numstat", "--format=@%at %aN"],
    capture_output=True, text=True, check=True,
).stdout

LANGUAGES = {
    ".go": "Go", ".ts": "TypeScript", ".tsx": "TypeScript", ".js": "JavaScript", ".py": "Python",
    ".rs": "Rust", ".swift": "Swift", ".lua": "Lua", ".md": "Markdown", ".css": "CSS",
    ".html": "HTML", ".sh": "Shell", ".json": "JSON", ".toml": "TOML", ".yml": "YAML",
    ".yaml": "YAML", ".c": "C", ".h": "C", ".rb": "Ruby", ".java": "Java", ".kt": "Kotlin",
}


def skipped(path):
    """Vendored, minified and lock files say little about the work."""
    return "vendor/" in path or ".min." in path or path.endswith((".lock", "-lock.json", ".sum"))


commits, authors, files, languages = [], collections.Counter(), collections.Counter(), collections.Counter()
added = removed = 0
for line in log.splitlines():
    if line.startswith("@"):
        at, name = line[1:].split(" ", 1)
        commits.append(datetime.datetime.fromtimestamp(int(at)))
        authors[name] += 1
    elif line.strip():
        a, r, path = line.split("\t", 2)
        path = path.split(" => ")[-1].rstrip("}")
        if a != "-" and not skipped(path):
            added, removed = added + int(a), removed + int(r)
            files[path] += int(a) + int(r)
            languages[LANGUAGES.get(os.path.splitext(path)[1], "Other")] += int(a) + int(r)

today = datetime.date.today()
per_day = collections.Counter(c.date() for c in commits)
daily = [per_day[today - datetime.timedelta(days=d)] for d in range(days - 1, -1, -1)]
# Commits by weekday and by two hours of the day.
week = [[0] * 12 for _ in range(7)]
for c in commits:
    week[c.weekday()][c.hour // 2] += 1

print(json.dumps({
    "commits": len(commits),
    "added": added,
    "removed": removed,
    "authors": len(authors),
    "daily": daily,
    "series": [{"name": "commits", "values": daily, "color": "violet"}],
    "people": [{"label": n, "value": v} for n, v in authors.most_common(6)],
    "languages": [{"label": n, "value": v} for n, v in languages.most_common(6)],
    "files": [{"label": os.path.basename(p), "value": v} for p, v in files.most_common(6)],
    "week": [{"label": d, "values": week[i]} for i, d in enumerate(["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"])],
}))
