import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_links  # noqa: E402


class CheckLinksTest(unittest.TestCase):
    def test_parse_link_target_handles_titles_and_angles(self) -> None:
        self.assertEqual(check_links.parse_link_target('path/to/doc.md "Title"'), "path/to/doc.md")
        self.assertEqual(check_links.parse_link_target("<path with space.md> 'Title'"), "path with space.md")
        self.assertEqual(check_links.parse_link_target("simple.md (title)"), "simple.md")

    def test_strip_code_ignores_fenced_indented_and_inline_links(self) -> None:
        text = "\n".join(
            [
                "[visible](visible.md)",
                "`[inline](inline.md)`",
                "",
                "    [indented](indented.md)",
                "",
                "```md",
                "[fenced](fenced.md)",
                "```",
                "[after](after.md)",
            ]
        )
        cleaned = check_links.strip_code(text)
        self.assertIn("[visible](visible.md)", cleaned)
        self.assertIn("[after](after.md)", cleaned)
        self.assertNotIn("inline.md", cleaned)
        self.assertNotIn("indented.md", cleaned)
        self.assertNotIn("fenced.md", cleaned)

    def test_heading_slugs(self) -> None:
        text = (
            "# Hello, World!\n\n"
            "## Interface groups\n\n"
            "## `Code` Heading\n\n"
            "## Event / telemetry envelope\n\n"
            "## See [Service descriptor](service-descriptor.md)\n\n"
            '<a id="explicit-anchor"></a>\n'
        )
        slugs = check_links.heading_slugs(text)
        self.assertIn("hello-world", slugs)
        self.assertIn("interface-groups", slugs)
        self.assertIn("code-heading", slugs)
        self.assertIn("event--telemetry-envelope", slugs)
        self.assertIn("see-service-descriptor", slugs)
        self.assertIn("explicit-anchor", slugs)

    def test_check_markdown_file_valid_links_titles_percent_encoding_anchors_references(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            target = root / "valid.md"
            target.write_text("# Valid Section\n", encoding="utf-8")
            spaced = root / "valid file.md"
            spaced.write_text("# Spaced\n", encoding="utf-8")
            source = root / "source.md"
            source.write_text(
                "\n".join(
                    [
                        "[basic](valid.md)",
                        '[title](valid.md "A title")',
                        "[angle](<valid file.md> 'Title')",
                        "[encoded](valid%20file.md)",
                        "[anchor](valid.md#valid-section)",
                        "[ref]: valid.md#valid-section \"Ref title\"",
                        "Use [the ref][ref].",
                    ]
                ),
                encoding="utf-8",
            )
            broken, leaks = check_links.check_markdown_file(source, root)
            self.assertEqual(broken, [])
            self.assertEqual(leaks, [])

    def test_check_markdown_file_reports_broken_target_anchor_reference(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            target = root / "valid.md"
            target.write_text("# Valid Section\n", encoding="utf-8")
            source = root / "source.md"
            source.write_text(
                "\n".join(
                    [
                        "[missing](missing.md)",
                        "[outside](../outside.md)",
                        "[bad anchor](valid.md#missing-section)",
                        "[self anchor](#valid-source)",
                        "[bad self anchor](#missing-self-section)",
                        '<img src="missing.png" alt="missing">',
                        '<a href="missing-target.html">missing</a>',
                        '<a href="#missing-html-anchor">missing html anchor</a>',
                        "Use [missing ref][nope].",
                        "`[inline](also-missing.md)`",
                        "",
                        "    [indented](indented-missing.md)",
                        "",
                        "```text",
                        "[fenced](fenced-missing.md)",
                        "```",
                    ]
                ),
                encoding="utf-8",
            )
            source.write_text("# Valid Source\n\n" + source.read_text(encoding="utf-8"), encoding="utf-8")
            broken, _ = check_links.check_markdown_file(source, root)
            targets = [target for _, target in broken]
            self.assertIn("missing.md", targets)
            self.assertIn("../outside.md (outside repository)", targets)
            self.assertIn("valid.md#missing-section (missing anchor)", targets)
            self.assertIn("#missing-self-section (missing anchor)", targets)
            self.assertIn("missing.png", targets)
            self.assertIn("missing-target.html", targets)
            self.assertIn("#missing-html-anchor (missing anchor)", targets)
            self.assertIn("[nope] (missing reference definition)", targets)
            self.assertNotIn("#valid-source (missing anchor)", targets)
            self.assertFalse(any("inline" in target for target in targets))
            self.assertFalse(any("indented" in target for target in targets))
            self.assertFalse(any("fenced" in target for target in targets))

    def test_check_markdown_file_accepts_valid_html_and_same_file_anchor(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "asset.svg").write_text("<svg/>", encoding="utf-8")
            (root / "asset2.svg").write_text("<svg/>", encoding="utf-8")
            sub = root / "sub"
            sub.mkdir()
            (sub / "target.md").write_text("# Target Heading\n", encoding="utf-8")
            source = root / "README.md"
            source.write_text(
                "\n".join(
                    [
                        "# Source Heading",
                        "[local](#source-heading)",
                        "[html local](#explicit-anchor)",
                        '[nested](sub/target.md#target-heading)',
                        '<a id="explicit-anchor"></a>',
                        '<img src="asset.svg" alt="asset">',
                        '<img src="asset2.svg" srcset="asset.svg 1x, asset2.svg 2x" alt="srcset">',
                        "<a href='sub/target.md'>target</a>",
                        '<img src="data:image/png;base64,AAAA" alt="data">',
                        '<img src="//cdn.example/asset.png" alt="protocol relative">',
                        '<a href="/docs/page">site root</a>',
                        '<div data-src="not-a-link.png"></div>',
                        '<svg><image xlink:href="not-a-link.svg" /></svg>',
                        '<img src="https://example.com/asset.png" alt="remote">',
                    ]
                ),
                encoding="utf-8",
            )
            broken, leaks = check_links.check_markdown_file(source, root)
            self.assertEqual(broken, [])
            self.assertEqual(leaks, [])

    def test_check_markdown_file_ignores_html_attributes_in_code(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            source = root / "source.md"
            source.write_text(
                "\n".join(
                    [
                        "# Source",
                        '`<img src="inline-missing.png">`',
                        "",
                        '    <img src="indented-missing.png">',
                        "",
                        "```html",
                        '<img src="fenced-missing.png">',
                        "```",
                    ]
                ),
                encoding="utf-8",
            )
            broken, _ = check_links.check_markdown_file(source, root)
            self.assertEqual(broken, [])


if __name__ == "__main__":
    unittest.main()
