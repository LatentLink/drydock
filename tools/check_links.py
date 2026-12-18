#!/usr/bin/env python3
"""Check project Markdown links, anchors, reference links, raw HTML attributes, and local path leaks.

Checks Markdown inline/reference links, same-file and cross-file heading/HTML-id
anchors, and raw HTML src/href/srcset attributes (for example README hero images).
Skips .git, .bin, and vendored third-party skills under .agents/skills. Path
existence checks are authoritative on case-sensitive filesystems; run in
CI/Linux to catch casing mismatches on case-insensitive local filesystems.
Exits non-zero on failure.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path
from urllib.parse import unquote

ROOT = Path(__file__).resolve().parent.parent
SKIP_PARTS = {".git", ".agents", ".bin"}
LOCAL_PATH_RE = re.compile(r"/(?:home|Users)/[^/\s]+/")
FENCE_OPEN_RE = re.compile(r"^[ \t]{0,3}(`{3,}|~{3,})")
FENCE_CLOSE_RE = re.compile(r"^[ \t]{0,3}(`{3,}|~{3,})[ \t]*$")
INLINE_CODE_RE = re.compile(r"(`+)(.+?)\1")
INLINE_LINK_RE = re.compile(r"!?\[[^\]]*\]\(((?:[^()\\]|\\.|\([^()]*\))*)\)")
REF_DEF_RE = re.compile(r"^[ \t]{0,3}\[([^\]]+)\]:[ \t]*(?:<([^>]+)>|(\S+))")
REF_USE_RE = re.compile(r"!?\[([^\]]*)\]\[([^\]]*)\]")
HTML_TAG_RE = re.compile(r"<[A-Za-z][^>]*>")
HTML_ATTR_RE = re.compile(
    r'''(?is)(?<![\w:-])(?P<name>srcset|src|href)\s*=\s*(?:"(?P<double>[^"]*)"|'(?P<single>[^']*)'|(?P<unquoted>[^\s>]+))'''
)  # noqa: E501
HTML_ID_RE = re.compile(
    r'''(?is)(?<![\w:-])(?:id|name)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))'''
)
HEADING_RE = re.compile(r"^[ \t]{0,3}#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$")
SCHEME_RE = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:")


def strip_block_code(text: str) -> str:
    """Remove fenced and indented code blocks while preserving line structure."""
    kept: list[str] = []
    fence_char: str | None = None
    fence_len = 0
    in_indented = False
    prev_blank = True

    for line in text.splitlines():
        if fence_char is not None:
            close = FENCE_CLOSE_RE.match(line)
            if close and close.group(1)[0] == fence_char and len(close.group(1)) >= fence_len:
                fence_char = None
            kept.append("")
            continue

        opening = FENCE_OPEN_RE.match(line)
        if opening:
            fence_char = opening.group(1)[0]
            fence_len = len(opening.group(1))
            in_indented = False
            kept.append("")
            prev_blank = True
            continue

        if in_indented:
            if not line.strip():
                kept.append("")
                continue
            if line.startswith("    ") or line.startswith("\t"):
                kept.append("")
                continue
            in_indented = False

        if not line.strip():
            kept.append("")
            prev_blank = True
            continue
        if (line.startswith("    ") or line.startswith("\t")) and prev_blank:
            in_indented = True
            kept.append("")
            continue
        kept.append(line)
        prev_blank = False

    return "\n".join(kept)


def strip_inline_code(text: str) -> str:
    """Remove inline code spans line by line."""
    return "\n".join(INLINE_CODE_RE.sub("", line) for line in text.splitlines())


def strip_code(text: str) -> str:
    return strip_inline_code(strip_block_code(text))


def parse_link_target(raw: str) -> str:
    raw = raw.strip()
    if raw.startswith("<"):
        end = raw.find(">")
        if end != -1:
            return raw[1:end].strip()
    parts = raw.split()
    return parts[0] if parts else ""


def normalize_label(label: str) -> str:
    return re.sub(r"\s+", " ", label.strip().lower())


def strip_markdown_link_syntax(text: str) -> str:
    """Keep visible link/image text when deriving heading anchors."""
    text = re.sub(r"!\[([^\]]*)\]\([^)]*\)", r"\1", text)
    text = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", text)
    return re.sub(r"\[([^\]]*)\]\[[^\]]*\]", r"\1", text)


def slugify_heading(heading: str) -> str:
    # Match GitHub's heading anchor behavior: remove Markdown link syntax and
    # punctuation, then convert each whitespace character to a hyphen (runs of
    # spaces yield multiple hyphens).
    slug = strip_markdown_link_syntax(heading).strip().lower()
    slug = re.sub(r"[^\w\s-]", "", slug)
    return re.sub(r"\s", "-", slug.strip())


def heading_slugs(text: str) -> set[str]:
    stripped = strip_block_code(text)
    slugs: set[str] = set()
    counts: dict[str, int] = {}
    for tag_match in HTML_TAG_RE.finditer(stripped):
        for attr_match in HTML_ID_RE.finditer(tag_match.group(0)):
            anchor = attr_match.group(1) or attr_match.group(2) or attr_match.group(3) or ""
            if anchor.strip():
                slugs.add(anchor.strip())
    for line in stripped.splitlines():
        match = HEADING_RE.match(line)
        if not match:
            continue
        base = slugify_heading(match.group(1))
        count = counts.get(base, 0)
        counts[base] = count + 1
        slugs.add(base if count == 0 else f"{base}-{count}")
    return slugs


def iter_markdown() -> list[Path]:
    paths: list[Path] = []
    for path in ROOT.rglob("*.md"):
        if any(part in SKIP_PARTS for part in path.parts):
            continue
        paths.append(path)
    return sorted(paths)


def cached_slugs(
    path: Path,
    anchor_cache: dict[Path, set[str]],
) -> set[str]:
    slugs = anchor_cache.get(path)
    if slugs is None:
        slugs = heading_slugs(path.read_text(encoding="utf-8"))
        anchor_cache[path] = slugs
    return slugs


def check_target(
    source: Path,
    root: Path,
    target: str,
    anchor_cache: dict[Path, set[str]],
    broken: list[tuple[str, str]],
) -> None:
    target = target.strip()
    if not target:
        return
    if target.startswith(("/", "//")) or SCHEME_RE.match(target):
        return
    source_rel = str(source.relative_to(root))
    if target.startswith("#"):
        fragment = unquote(target[1:])
        if not fragment:
            return
        slugs = cached_slugs(source, anchor_cache)
        if fragment not in slugs and fragment.lower() not in slugs:
            broken.append((source_rel, f"{target} (missing anchor)"))
        return

    path_part, _, fragment = target.partition("#")
    path_part = path_part.split("?", 1)[0]
    if not path_part:
        return
    decoded_path = unquote(path_part)
    resolved = (source.parent / decoded_path).resolve()
    root_resolved = root.resolve()
    if resolved != root_resolved and root_resolved not in resolved.parents:
        broken.append((source_rel, f"{path_part} (outside repository)"))
        return
    if not resolved.exists():
        broken.append((source_rel, path_part))
        return
    if fragment and resolved.is_file() and resolved.suffix.lower() in {".md", ".markdown"}:
        slugs = cached_slugs(resolved, anchor_cache)
        decoded_fragment = unquote(fragment)
        if decoded_fragment not in slugs and decoded_fragment.lower() not in slugs:
            broken.append((source_rel, f"{path_part}#{fragment} (missing anchor)"))


def check_markdown_file(
    path: Path,
    root: Path,
    anchor_cache: dict[Path, set[str]] | None = None,
) -> tuple[list[tuple[str, str]], list[str]]:
    if anchor_cache is None:
        anchor_cache = {}
    raw = path.read_text(encoding="utf-8")
    leaks: list[str] = []
    if LOCAL_PATH_RE.search(raw):
        leaks.append(str(path.relative_to(root)))

    text = strip_code(raw)
    broken: list[tuple[str, str]] = []
    source_rel = str(path.relative_to(root))
    definitions: dict[str, str] = {}

    for line in text.splitlines():
        match = REF_DEF_RE.match(line)
        if not match:
            continue
        label = normalize_label(match.group(1))
        target = match.group(2) or match.group(3) or ""
        definitions[label] = target
        check_target(path, root, target, anchor_cache, broken)

    for match in INLINE_LINK_RE.finditer(text):
        target = parse_link_target(match.group(1))
        check_target(path, root, target, anchor_cache, broken)

    for match in REF_USE_RE.finditer(text):
        label = normalize_label(match.group(2) or match.group(1))
        if label and label not in definitions:
            broken.append((source_rel, f"[{label}] (missing reference definition)"))

    for tag_match in HTML_TAG_RE.finditer(text):
        for attr_match in HTML_ATTR_RE.finditer(tag_match.group(0)):
            name = attr_match.group("name").lower()
            value = (
                attr_match.group("double")
                or attr_match.group("single")
                or attr_match.group("unquoted")
                or ""
            )
            if name == "srcset":
                stripped = value.strip()
                if stripped.startswith(("/", "//")) or SCHEME_RE.match(stripped):
                    check_target(path, root, stripped, anchor_cache, broken)
                    continue
                for candidate in stripped.split(","):
                    candidate = candidate.strip()
                    if not candidate:
                        continue
                    check_target(path, root, candidate.split()[0], anchor_cache, broken)
            else:
                check_target(path, root, value, anchor_cache, broken)

    return broken, leaks


def main() -> int:
    broken: list[tuple[str, str]] = []
    local_leaks: list[str] = []
    anchor_cache: dict[Path, set[str]] = {}
    files = iter_markdown()

    for path in files:
        file_broken, file_leaks = check_markdown_file(path, ROOT, anchor_cache)
        broken.extend(file_broken)
        local_leaks.extend(file_leaks)

    print(f"Checked {len(files)} Markdown files")
    if broken:
        print(f"Broken links/anchors/references: {len(broken)}")
        for source, target in broken:
            print(f"  {source}: {target}")
    if local_leaks:
        print(f"Local path leaks: {len(local_leaks)}")
        for source in local_leaks:
            print(f"  {source}")

    if broken or local_leaks:
        return 1
    print("Links and path checks OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
