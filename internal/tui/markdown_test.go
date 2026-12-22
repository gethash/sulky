package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// plainMD renders md at width w and strips the styles.
func plainMD(md string, w int) []string {
	var out []string
	for _, l := range renderMarkdown(md, w) {
		out = append(out, ansi.Strip(l))
	}
	return out
}

func withOSC8(t *testing.T, on bool) {
	t.Helper()
	old := mdOSC8
	mdOSC8 = on
	t.Cleanup(func() { mdOSC8 = old })
}

// Every construct of board 911 in its plain-text drawing: the glyphs, the
// indents and the wrapping.
func TestRenderMarkdown(t *testing.T) {
	withOSC8(t, false)
	tests := []struct {
		name string
		md   string
		w    int
		want []string
	}{
		{"headings", "# Title\n## Sub\ntext\n### Third\n\n#### Fourth\ntext", 40, []string{
			"Title", "", "Sub", "text", "", "Third", "", "Fourth", "text"}},
		{"emphasis and code", "**bold** and *it* and ~~gone~~ and `code` and __b__ and _i_", 60, []string{
			"bold and it and gone and `code` and b and i"}},
		{"paragraph reflows", "one two\nthree four five six\n\nnext", 12, []string{
			"one two", "three four", "five six", "", "next"}},
		{"hard break", "one  \ntwo\\\nthree", 40, []string{"one", "two", "three"}},
		{"bullets and nesting", "- a\n  - b\n    - c\n- d", 40, []string{
			" • a", "   ◦ b", "     ◦ c", " • d"}},
		{"ordered keeps numbers", "3. three\n4. four", 40, []string{" 3. three", " 4. four"}},
		{"ordered aligns", "9. nine\n10. ten", 40, []string{
			"  9. nine", " 10. ten"}},
		{"list item wraps with a hang", "- aaa bbb ccc ddd eee fff", 14, []string{
			" • aaa bbb ccc", "   ddd eee fff"}},
		{"nested under ordered", "1. one\n   - sub\n2. two", 40, []string{
			" 1. one", "    ◦ sub", " 2. two"}},
		{"loose list", "- a\n\n- b", 40, []string{" • a", "", " • b"}},
		{"tasks", "- [x] done\n- [ ] open", 40, []string{" [✓] done", " [ ] open"}},
		{"quote", "> quoted words here\n> and more", 14, []string{
			" │ quoted", " │ words here", " │ and more"}},
		{"quote paragraphs", "> a\n>\n> b", 40, []string{" │ a", " │", " │ b"}},
		{"rule", "a\n\n---\n\nb", 10, []string{"a", "", "──────────", "", "b"}},
		{"rule then heading", "---\n### Next", 10, []string{"──────────", "Next"}},
		{"fenced code", "```ts\nlet a = 1;\n\n\tb()\n```", 40, []string{
			" ts", " ┃ let a = 1;", " ┃", " ┃     b()"}},
		{"fence without language", "```\nx\n```", 40, []string{" ┃ x"}},
		{"code is cut, not wrapped", "```\n0123456789abcdef\n```", 12, []string{" ┃ 01234567…"}},
		{"unclosed fence while streaming", "text\n\n```go\nx := 1", 40, []string{
			"text", "", " go", " ┃ x := 1"}},
		{"indented code", "    plain\n    code", 40, []string{" ┃ plain", " ┃ code"}},
		{"table", "| Cart | Before | After |\n|---|---:|:---:|\n| 3 × 4.11 | 12.33 | 12.34 |\n| a | 8.1 | 8 |", 80, []string{
			" ┌──────────┬────────┬───────┐",
			" │ Cart     │ Before │ After │",
			" ├──────────┼────────┼───────┤",
			" │ 3 × 4.11 │  12.33 │ 12.34 │",
			" │ a        │    8.1 │   8   │",
			" └──────────┴────────┴───────┘"}},
		{"table without its separator row is text", "| a | b |\n", 40, []string{"| a | b |"}},
		{"image", "![Totals in the cart](docs/cart-totals.png)", 60, []string{
			" image docs/cart-totals.png · Totals in the cart"}},
		{"image without alt", "see ![](a.png) here", 60, []string{"see image a.png here"}},
		{"link without OSC 8 names its host", "[VAT rules](https://www.example.org/vat#r) ask", 60, []string{
			"VAT rules (example.org) ask"}},
		{"link that is its address", "<https://example.org/a>", 60, []string{"https://example.org/a"}},
		{"link text is its address", "[https://example.org](https://example.org)", 60, []string{"https://example.org"}},
		{"mail link", "[me](mailto:a@b.org)", 60, []string{"me (a@b.org)"}},
		{"anchor link has no host", "[top](#top)", 60, []string{"top"}},
		{"entities and escapes", `a &amp; b \*not\* &lt;x&gt;`, 60, []string{"a & b *not* <x>"}},
		{"long word is cut into lines", "abcdefghijklmnop", 8, []string{"abcdefgh", "ijklmnop"}},
		{"nothing", " \n\n", 40, nil},
		{"html block stays text", "<div>hi</div>", 40, []string{"<div>hi</div>"}},
		{"br is a break", "a<br>b", 40, []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := plainMD(tt.md, tt.w)
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("%q at %d:\n%s\nwant\n%s", tt.md, tt.w, strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// A table wider than the pane shrinks its widest column and cuts the cells
// with “…”.
func TestRenderMarkdownNarrowTable(t *testing.T) {
	withOSC8(t, false)
	md := "| Name | Note |\n|---|---|\n| a | a very long explanation indeed |"
	got := plainMD(md, 24)
	for _, l := range got {
		if lipgloss.Width(l) > 24 {
			t.Fatalf("too wide: %q", l)
		}
	}
	if !strings.Contains(strings.Join(got, "\n"), "…") || !strings.Contains(got[1], "Name") {
		t.Fatalf("table:\n%s", strings.Join(got, "\n"))
	}
	// Inline marks inside cells draw like anywhere else.
	got = plainMD("| `x` | **y** |\n|---|---|\n| [l](https://example.org) | z |", 60)
	if !strings.Contains(got[3], "l (example.org)") || !strings.Contains(got[1], "`x`") {
		t.Fatalf("cells:\n%s", strings.Join(got, "\n"))
	}
}

// board107MD is the board's agent message.
const board107MD = "# Rounding tax per order\n## What changed\n**Rounding** now happens once in `orderTotal()`, not per line item – as the\n[VAT rounding rules](https://example.org/vat#rounding) ask for. Line items\nstay *exact*.\n- `src/cart/tax.ts` – rounding moved\n  - `lineTax()` returns exact values\n  - `orderTotal()` rounds once\n- `src/cart/tax.test.ts` – three new tests\n\n1. Run the tests\n2. Check the cart page\n3. Merge\n\n- [x] tests pass\n- [ ] update the changelog\n\n> Rounding per order can change a total by one cent compared to the old\n> invoices.\n\n---\n### Before and after\n\n| Cart     | Before | After |\n|----------|-------:|------:|\n| 3 × 4.11 |  12.33 | 12.34 |\n| 2 × 4.05 |   8.10 |  8.10 |\n\n```ts\nexport function orderTotal(lines: Line[]): number {\n  const exact = lines.reduce((sum, l) => sum + lineTax(l), 0);\n  return Math.round(exact * 100) / 100;\n}\n```\n\n![Totals in the cart](docs/cart-totals.png)"

func TestRenderMarkdownBoard107(t *testing.T) {
	withOSC8(t, true)
	want := []string{
		"Rounding tax per order",
		"",
		"What changed",
		"Rounding now happens once in `orderTotal()`, not per line item – as the VAT",
		"rounding rules ask for. Line items stay exact.",
		"",
		" • `src/cart/tax.ts` – rounding moved",
		"   ◦ `lineTax()` returns exact values",
		"   ◦ `orderTotal()` rounds once",
		" • `src/cart/tax.test.ts` – three new tests",
		"",
		" 1. Run the tests",
		" 2. Check the cart page",
		" 3. Merge",
		"",
		" [✓] tests pass",
		" [ ] update the changelog",
		"",
		" │ Rounding per order can change a total by one cent compared to the old",
		" │ invoices.",
		"",
		strings.Repeat("─", 80),
		"Before and after",
		"",
		" ┌──────────┬────────┬───────┐",
		" │ Cart     │ Before │ After │",
		" ├──────────┼────────┼───────┤",
		" │ 3 × 4.11 │  12.33 │ 12.34 │",
		" │ 2 × 4.05 │   8.10 │  8.10 │",
		" └──────────┴────────┴───────┘",
		"",
		" ts",
		" ┃ export function orderTotal(lines: Line[]): number {",
		" ┃   const exact = lines.reduce((sum, l) => sum + lineTax(l), 0);",
		" ┃   return Math.round(exact * 100) / 100;",
		" ┃ }",
		"",
		" image docs/cart-totals.png · Totals in the cart",
	}
	got := plainMD(board107MD, 80)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("board 911:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The marks are SGR and OSC 8 only: bold, italic and underline on the
// text, dim on the glyphs, the link's address in an OSC 8.
func TestRenderMarkdownStyles(t *testing.T) {
	has := func(t *testing.T, line, want string) {
		t.Helper()
		if !strings.Contains(line, want) {
			t.Fatalf("%q lacks %q", line, want)
		}
	}
	t.Run("title is bold and underlined, h2 bold only", func(t *testing.T) {
		got := renderMarkdown("# A\n\n## B", 40)
		want := lipgloss.NewStyle().Bold(true).Underline(true).Render("A")
		has(t, got[0], want)
		if got[2] != lipgloss.NewStyle().Bold(true).Render("B") {
			t.Fatalf("h2: %q", got[2])
		}
	})
	t.Run("emphasis", func(t *testing.T) {
		got := renderMarkdown("**b** *i*", 40)[0]
		has(t, got, lipgloss.NewStyle().Bold(true).Render("b"))
		has(t, got, lipgloss.NewStyle().Italic(true).Render("i"))
	})
	t.Run("glyphs are dim, the text is not", func(t *testing.T) {
		got := renderMarkdown("- item", 40)[0]
		if got != sDim.Render(" • ")+"item" {
			t.Fatalf("%q", got)
		}
	})
	t.Run("code keeps dim backticks around ink", func(t *testing.T) {
		got := renderMarkdown("a `b` c", 40)[0]
		want := "a " + sDim.Render("`") + "b" + sDim.Render("`") + " c"
		if got != want {
			t.Fatalf("%q want %q", got, want)
		}
	})
	t.Run("link is OSC 8 where supported", func(t *testing.T) {
		withOSC8(t, true)
		got := renderMarkdown("[x](https://example.org/a)", 40)[0]
		has(t, got, "\x1b]8;;https://example.org/a")
		has(t, got, "\x1b[4")
	})
	t.Run("link names its host elsewhere", func(t *testing.T) {
		withOSC8(t, false)
		got := renderMarkdown("[x](https://example.org/a)", 40)[0]
		if strings.Contains(got, "\x1b]8;") {
			t.Fatalf("OSC 8 without support: %q", got)
		}
		has(t, got, sDim.Render("(example.org)"))
	})
	t.Run("done tasks are dim", func(t *testing.T) {
		got := renderMarkdown("- [x] done\n- [ ] open", 40)
		has(t, got[0], sDim.Render("done"))
		if strings.Contains(got[1], sDim.Render("open")) {
			t.Fatalf("open task dimmed: %q", got[1])
		}
	})
	t.Run("a quote is dim", func(t *testing.T) {
		has(t, renderMarkdown("> q", 40)[0], sDim.Render("q"))
	})
}

// Whatever an agent writes, no line is wider than the pane.
func TestRenderMarkdownFits(t *testing.T) {
	for _, withLinks := range []bool{false, true} {
		withOSC8(t, withLinks)
		for _, md := range []string{
			board107MD,
			"| a very wide table header | and another one that is wide | third |\n|---|---|---|\n| x | y | z |",
			"- [ ] " + strings.Repeat("word ", 30) + "\n  - " + strings.Repeat("deep ", 30),
			"> > " + strings.Repeat("nested quote ", 10),
			"```\n" + strings.Repeat("x", 300) + "\n```",
			"日本語のとても長い行です。" + strings.Repeat("日本語", 30),
			"[" + strings.Repeat("long link text ", 8) + "](https://example.org/x)",
		} {
			for _, w := range []int{8, 12, 20, 33, 80, 120} {
				for _, l := range renderMarkdown(md, w) {
					if lipgloss.Width(l) > w {
						t.Fatalf("width %d, line %d cells: %q", w, lipgloss.Width(l), ansi.Strip(l))
					}
				}
			}
		}
	}
}

// Text that is still streaming renders as what it is so far, at every cut.
func TestRenderMarkdownStreamingPrefixes(t *testing.T) {
	for i := range len(board107MD) {
		for _, l := range renderMarkdown(board107MD[:i], 60) {
			if lipgloss.Width(l) > 60 {
				t.Fatalf("prefix %d: %q", i, ansi.Strip(l))
			}
		}
	}
}
