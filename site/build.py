#!/usr/bin/env python3
"""Build the project site (https://flurit.github.io/applygate/) into a directory.

    python3 site/build.py OUT

Copies the landing page and its images, renders a few docs as pages of their
own (PAGES below) and writes sitemap.xml. The pages are made from the Markdown
in docs/, so they cannot drift from it. The build fails on a link to a file
that is not in the repository, so a renamed doc is caught here, not by a
reader. Needs the Markdown package pinned in site/requirements.txt.
"""

import html
import json
import pathlib
import re
import shutil
import subprocess
import sys

import markdown

ROOT = pathlib.Path(__file__).resolve().parent.parent
BASE = "https://flurit.github.io/applygate/"
REPO = "https://github.com/Flurit/applygate"

# Copied as they are: (source, name on the site).
STATIC = [
    ("site/index.html", "index.html"),
    ("site/pr-comment.png", "pr-comment.png"),
    ("docs/assets/demo.svg", "demo.svg"),
    ("docs/assets/social-preview.png", "social-preview.png"),
    # Google Search Console ownership check for the URL-prefix property.
    ("site/google521d4fd5d21b7c58.html", "google521d4fd5d21b7c58.html"),
]

# A page is a list of parts, rendered in order:
#   {"file": PATH}                      a whole Markdown file
#   {"file": PATH, "section": HEADING}  one section of it ("nth" picks among equal headings)
#   {"text": MARKDOWN}                  text written here; links are relative to docs/
# "title" replaces the part's first heading and "shift" moves its heading levels down.
# The landing page has to link to every page and to the sitemap; build() checks.
PAGES = [
    {
        "slug": "replays",
        "title": "Would applygate have caught it? Three AI agent incidents replayed",
        "description": "Three public incidents where an AI coding agent destroyed production infrastructure or a database, replayed against applygate, with the verdict on each step.",
        "parts": [{"file": "docs/replays.md"}],
    },
    {
        "slug": "databases",
        "title": "Database guardrails for AI coding agents: applygate",
        "description": "How applygate judges psql, Prisma, Rails, Django and other database tools before a coding agent runs them: by what they do to the data and which database they reach.",
        "parts": [
            {
                "text": """# Database guardrails for AI coding agents

applygate checks database clients (psql, mysql, sqlite3, mongosh, redis-cli and others) and ORM and migration tools (Prisma, Drizzle, Rails, Django, Alembic and others) before a coding agent runs them. Each command gets a class from what it would do to the data, and a verdict from the tier of the database it reaches. So `prisma migrate reset` is blocked when `DATABASE_URL` points at production, even from a directory you marked disposable.

| Command | Protected | Standard | Disposable |
|---|---|---|---|
| Database destroys: `DROP TABLE`, `TRUNCATE`, `DELETE` with no `WHERE`, `prisma migrate reset`, `rails db:drop`, `FLUSHALL` | block | ask | allow |
| Database changes: migrations, `prisma db push`, other writes | ask | allow | allow |
| SQL applygate cannot read: an interactive prompt, `$(…)` in a query, `\\gexec` | ask | ask | allow |

Database coverage arrived in v0.11.0 and is a preview, on by default. A database applygate cannot resolve counts as protected, and in a repository with no `.applygate.yaml` every directory is protected, so `psql -c 'DELETE FROM users'` is blocked there even against `localhost`. `applygate init --for app` writes a starter config for an application repository, where local databases are standard and a database on another machine is protected ([config.md](config.md)).

The rest of this page is the two database sections of [the policy reference](policy.md). What applygate cannot see is in [limits.md](limits.md).
"""
            },
            {
                "file": "docs/policy.md",
                "section": "Databases",
                "nth": 1,
                "title": "What each command counts as",
            },
            {
                "file": "docs/policy.md",
                "section": "Databases",
                "nth": 2,
                "title": "Which database a command is judged by",
            },
        ],
    },
    {
        "slug": "claude-code",
        "title": "Set up applygate as a Claude Code hook",
        "description": "Install applygate as a Claude Code PreToolUse hook or plugin, so Terraform, cloud CLI and database commands are checked before Claude Code runs them.",
        "parts": [
            {
                "text": """# Set up applygate in Claude Code

applygate runs as a Claude Code PreToolUse hook. Before Claude Code runs a command, applygate checks it and answers allow, ask or block, with a reason Claude can act on. There are two ways to install it: `applygate init`, which writes the hook and a config, or the Claude Code plugin.

- **An ask is a prompt.** Claude Code shows its permission prompt with applygate's reason, except in the `acceptEdits`, `plan` and `dontAsk` modes, where applygate enforces an ask as a block.
- **If applygate cannot run, the call is blocked,** on Claude Code 2.1.295 or later. Older versions let the call run.
- **What was tested, on which versions,** is in [hosts.md](hosts.md). To run it next to another hook, see [applygate alongside dcg](alongside-dcg.md).

## Install the binary

```bash
brew install Flurit/tap/applygate
```

The signed installer, aqua, mise and `go install` are in [install.md](install.md).
"""
            },
            {
                "file": "docs/install.md",
                "section": "Set up a repository",
                "title": "Install the hook with applygate init",
            },
            {
                "file": "plugin/claude-code/README.md",
                "shift": 1,
                "title": "Or install it as a Claude Code plugin",
            },
        ],
    },
    {
        "slug": "alongside-dcg",
        "title": "Running applygate alongside dcg (Destructive Command Guard)",
        "description": "What applygate and dcg each cover by default, how Claude Code combines two PreToolUse hooks, and how to install both.",
        "parts": [{"file": "docs/alongside-dcg.md"}],
    },
]

# Repository paths that are a page here, for links between the docs.
PUBLISHED = {
    "docs/replays.md": "replays",
    "docs/alongside-dcg.md": "alongside-dcg",
    "plugin/claude-code": "claude-code",
    "plugin/claude-code/README.md": "claude-code",
}

FENCE = re.compile(r"^\s*(```|~~~)")
HEADING = re.compile(r"^(#{1,6})\s+(.*?)\s*$")


def headings(lines):
    """Yield (index, level, text) for each heading outside a code block."""
    fenced = False
    for i, line in enumerate(lines):
        if FENCE.match(line):
            fenced = not fenced
        elif not fenced:
            m = HEADING.match(line)
            if m:
                yield i, len(m.group(1)), m.group(2)


def part_markdown(part):
    """Return (markdown, repository path its links are relative to)."""
    if "text" in part:
        return part["text"], "docs/_"
    path = part["file"]
    lines = (ROOT / path).read_text(encoding="utf-8").splitlines()
    heads = list(headings(lines))
    shift = part.get("shift", 0)
    if "section" in part:
        found = [h for h in heads if h[2] == part["section"]]
        nth = part.get("nth", 1)
        if len(found) < nth:
            sys.exit(f"{path}: no section {part['section']!r} number {nth}")
        start, level, _ = found[nth - 1]
        end = next((i for i, lv, _ in heads if i > start and lv <= level), len(lines))
        lines, heads = (
            lines[start:end],
            [(i - start, lv, t) for i, lv, t in heads if start <= i < end],
        )
        shift = 2 - level  # a section becomes a second-level heading
    for n, (i, level, text) in enumerate(heads):
        if n == 0 and "title" in part:
            text = part["title"]
        lines[i] = "#" * min(6, max(1, level + shift)) + " " + text
    return "\n".join(lines) + "\n", path


def slugify(text, seen):
    """The anchor GitHub gives a heading, so links written for GitHub keep working."""
    text = html.unescape(re.sub(r"<[^>]+>", "", text)).strip().lower()
    slug = re.sub(r"\s", "-", re.sub(r"[^\w\- ]", "", text))
    n = seen.get(slug, 0)
    seen[slug] = n + 1
    return slug if n == 0 else f"{slug}-{n}"


def link_target(href, source, ids):
    """Rewrite one link from the Markdown at `source` for the page it is rendered into."""
    if re.match(r"[a-z][a-z0-9+.-]*:", href):
        return href
    target, _, fragment = href.partition("#")
    anchor = "#" + fragment if fragment else ""
    if not target:
        if fragment in ids:
            return href
        if source == "docs/_":
            sys.exit(f"link to #{fragment}, which is not a heading on the page")
        return (
            f"{REPO}/blob/main/{source}{anchor}"  # a heading outside the section shown
        )
    path = (ROOT / source).parent.joinpath(target).resolve()
    if ROOT not in path.parents or not path.exists():
        sys.exit(f"{source}: link to {href}, which is not in the repository")
    rel = path.relative_to(ROOT).as_posix()
    if rel in PUBLISHED:
        return f"../{PUBLISHED[rel]}/{anchor}"
    return f"{REPO}/{'tree' if path.is_dir() else 'blob'}/main/{rel}{anchor}"


def render(page):
    rendered = []
    for part in page["parts"]:
        text, source = part_markdown(part)
        body = markdown.markdown(
            text, extensions=["tables", "fenced_code", "sane_lists"]
        )
        if "<img" in body:
            sys.exit(f"{source}: images are not copied to the site")
        rendered.append((body, source))
    seen, ids = {}, set()

    def with_id(m):
        slug = slugify(m.group(2), seen)
        ids.add(slug)
        return f'<h{m.group(1)} id="{html.escape(slug)}">{m.group(2)}</h{m.group(1)}>'

    rendered = [
        (re.sub(r"<h([1-6])>(.*?)</h\1>", with_id, body, flags=re.S), source)
        for body, source in rendered
    ]
    out = []
    for body, source in rendered:
        out.append(
            re.sub(
                r'<a href="([^"]*)"',
                lambda m: '<a href="%s"'
                % html.escape(
                    link_target(html.unescape(m.group(1)), source, ids), quote=True
                ),
                body,
            )
        )
    body = "\n".join(out)
    if len(re.findall(r"<h1[ >]", body)) != 1:
        sys.exit(f"{page['slug']}: a page needs exactly one top heading")
    # A wide table scrolls inside its own box instead of widening the page.
    return body.replace("<table>", '<div class="table"><table>').replace(
        "</table>", "</table></div>"
    )


def sources(page):
    return sorted(
        {p["file"] for p in page["parts"] if "file" in p}
        | {"site/build.py", "site/page.html"}
    )


def last_changed(paths):
    """The date of the last commit to any of the paths, or None outside a full git checkout."""
    try:
        out = subprocess.run(
            ["git", "-C", str(ROOT), "log", "-1", "--format=%cs", "--", *paths],
            capture_output=True,
            text=True,
            check=True,
        ).stdout.strip()
    except (OSError, subprocess.CalledProcessError):
        return None
    return out or None


def build(out):
    out.mkdir(parents=True, exist_ok=True)
    for source, name in STATIC:
        shutil.copyfile(ROOT / source, out / name)
    template = (ROOT / "site/page.html").read_text(encoding="utf-8")
    home = (ROOT / "site/index.html").read_text(encoding="utf-8")
    for name in [page["slug"] + "/" for page in PAGES] + ["sitemap.xml"]:
        if f'href="{name}"' not in home:
            sys.exit(f"site/index.html: no link to {name}")
    urls = [(BASE, last_changed(["site/index.html"]))]
    for page in PAGES:
        url = f"{BASE}{page['slug']}/"
        ld = {
            "@context": "https://schema.org",
            "@type": "TechArticle",
            "headline": page["title"],
            "description": page["description"],
            "url": url,
            "mainEntityOfPage": url,
            "isPartOf": {"@type": "WebSite", "name": "applygate", "url": BASE},
            "author": {
                "@type": "Organization",
                "name": "Flurit",
                "url": "https://flurit.ai/",
            },
            "publisher": {
                "@type": "Organization",
                "name": "Flurit",
                "url": "https://flurit.ai/",
            },
        }
        changed = last_changed(sources(page))
        if changed:
            ld["dateModified"] = changed
        fields = {
            "title": html.escape(page["title"]),
            "description": html.escape(page["description"], quote=True),
            "canonical": url,
            "jsonld": json.dumps(ld, indent=2, ensure_ascii=False).replace(
                "</", "<\\/"
            ),
            "content": render(page),
        }
        text = re.sub(r"\{\{(\w+)\}\}", lambda m: fields[m.group(1)], template)
        (out / page["slug"]).mkdir(exist_ok=True)
        (out / page["slug"] / "index.html").write_text(text, encoding="utf-8")
        urls.append((url, changed))
    lines = [
        '<?xml version="1.0" encoding="UTF-8"?>',
        '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">',
    ]
    for url, changed in urls:
        lastmod = f"<lastmod>{changed}</lastmod>" if changed else ""
        lines.append(f"  <url><loc>{url}</loc>{lastmod}</url>")
    lines.append("</urlset>")
    (out / "sitemap.xml").write_text("\n".join(lines) + "\n", encoding="utf-8")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    build(pathlib.Path(sys.argv[1]))
