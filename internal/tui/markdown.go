package tui

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// The TUI's one Markdown renderer (board 107): the plan pager and the
// transcript's agent messages draw through renderMarkdown. Text stays in
// ink; emphasis is SGR only (bold, italic, underline, strikethrough), and
// a mark the reader does not need goes while every structure keeps a
// glyph in dim ink: • ◦ for lists, │ for quotes, ┃ for code, box lines
// for tables, ─ for rules. Colour means state in sulky, so code gets no
// syntax colours. Inline code keeps its backticks so copied text stays
// valid Markdown. Widths are counted in cells; wrap happens inside list
// items and quotes with their indent. Only WGL4 glyphs are drawn.

// mdParser reads CommonMark with the GFM pieces agents write: tables,
// ~~strikethrough~~ and task lists. A half-written block parses as what
// it is so far (a table without its separator row is a paragraph), so
// the same call serves text that is still streaming.
//
// A bare http(s) address is a link too (Linkify): underlined, and clickable
// where the terminal draws OSC 8.
var mdParser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList,
	extension.NewLinkify(extension.WithLinkifyAllowedProtocols([]string{"http:", "https:"})))).Parser()

// mdOSC8 says the terminal draws OSC 8 hyperlinks: a link's text is then
// underlined and clickable, and without it the link's host follows the
// text in dim ink. Tests set it by hand.
var mdOSC8 = detectOSC8()

// detectOSC8 recognises the terminals known to draw OSC 8 hyperlinks from
// the environment; sulky never queries the terminal. Multiplexers
// swallow the sequence unless configured to pass it, so they count as
// not supporting it.
func detectOSC8() bool {
	if os.Getenv("TMUX") != "" || strings.HasPrefix(os.Getenv("TERM"), "screen") {
		return false
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "ghostty", "vscode", "Hyper", "rio", "Tabby":
		return true
	}
	switch os.Getenv("TERM") {
	case "xterm-kitty", "xterm-ghostty", "alacritty", "foot", "wezterm":
		return true
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" || os.Getenv("WT_SESSION") != "" {
		return true
	}
	v, _ := strconv.Atoi(os.Getenv("VTE_VERSION"))
	return v >= 5000
}

// mdRun is a piece of inline text with its marks.
type mdRun struct {
	text                        string
	bold, italic, under, strike bool
	dim                         bool
	link                        string
	brk                         bool // a hard line break
}

type mdRenderer struct {
	src   []byte
	osc8  bool
	depth int // list nesting
}

// mdCache memoises renderMarkdown's lines. The key is everything the output
// depends on: the text, the width, whether the terminal draws OSC 8 and the
// look (setLook's colours and profile, counted by lookGen). A finished
// message is drawn once per width and then hits; a streaming message's text
// grows every chunk, so it misses every frame, as it must. The TUI draws on
// one goroutine, so the map needs no lock.
var mdCache = map[mdKey][]string{}

// mdCacheMax bounds the memo: the pane shows a handful of messages at one
// width, the pagers one at theirs; past the bound the cache starts over
// rather than grow without end.
const mdCacheMax = 256

type mdKey struct {
	text string
	w    int
	osc8 bool
	look uint64
	dim  bool
}

// renderMarkdown lays md out for w cells, one string per line.
func renderMarkdown(md string, w int) []string { return renderMarkdownAs(md, w, false) }

// renderMarkdownDim lays md out as renderMarkdown does, its text in dim ink
// (an agent message that more calls follow in its turn).
func renderMarkdownDim(md string, w int) []string { return renderMarkdownAs(md, w, true) }

func renderMarkdownAs(md string, w int, dim bool) []string {
	md = strings.ReplaceAll(strings.TrimRight(md, "\n "), "\r\n", "\n")
	if strings.TrimSpace(md) == "" {
		return nil
	}
	w = max(w, 8)
	key := mdKey{text: md, w: w, osc8: mdOSC8, look: lookGen, dim: dim}
	if lines, ok := mdCache[key]; ok {
		return lines
	}
	src := []byte(md)
	doc := mdParser.Parse(text.NewReader(src))
	r := &mdRenderer{src: src, osc8: mdOSC8}
	lines := r.blocks(doc, w, dim, false)
	for i, l := range lines {
		lines[i] = truncate(l, w) // only a pane too narrow for the indents gets here
	}
	if len(mdCache) >= mdCacheMax {
		mdCache = map[mdKey][]string{}
	}
	mdCache[key] = lines
	return lines
}

// blocks renders the children of a container, a blank line between them
// (none inside a tight list item, none after a heading below the title unless a table follows, none between a rule and a heading).
func (r *mdRenderer) blocks(parent ast.Node, w int, dim, tight bool) []string {
	var out []string
	var prev ast.Node
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		lines := r.block(c, w, dim)
		if len(lines) == 0 {
			continue
		}
		if prev != nil && !tight && (headingLevel(prev) < 2 || isHeading(c) || isTable(c)) && !(isRule(prev) && isHeading(c)) {
			out = append(out, "")
		}
		out = append(out, lines...)
		prev = c
	}
	return out
}

func isHeading(n ast.Node) bool {
	_, ok := n.(*ast.Heading)
	return ok
}

func isTable(n ast.Node) bool {
	_, ok := n.(*east.Table)
	return ok
}

func isRule(n ast.Node) bool {
	_, ok := n.(*ast.ThematicBreak)
	return ok
}

func headingLevel(n ast.Node) int {
	if h, ok := n.(*ast.Heading); ok {
		return h.Level
	}
	return 0
}

func (r *mdRenderer) block(n ast.Node, w int, dim bool) []string {
	switch n := n.(type) {
	case *ast.Heading:
		base := mdRun{bold: true, under: n.Level == 1, dim: dim}
		return mdWrap(r.runs(n, base), w, r.osc8)
	case *ast.Paragraph, *ast.TextBlock:
		if img, ok := n.FirstChild().(*ast.Image); ok && img.NextSibling() == nil {
			// a picture on its own line: a placeholder indented like a list
			lines := mdWrap(r.runs(n, mdRun{dim: dim}), max(4, w-1), r.osc8)
			for i := range lines {
				lines[i] = " " + lines[i]
			}
			return lines
		}
		return mdWrap(r.runs(n, mdRun{dim: dim}), w, r.osc8)
	case *ast.List:
		return r.list(n, w, dim)
	case *ast.Blockquote:
		in := r.blocks(n, max(4, w-3), true, false)
		bar := sDim.Render(" │ ")
		out := make([]string, len(in))
		for i, l := range in {
			if l == "" {
				out[i] = sDim.Render(" │")
				continue
			}
			out[i] = bar + l
		}
		return out
	case *ast.ThematicBreak:
		return []string{sDim.Render(strings.Repeat("─", w))}
	case *ast.FencedCodeBlock:
		var out []string
		if lang := strings.TrimSpace(string(n.Language(r.src))); lang != "" {
			out = append(out, truncate(sDim.Render(" "+lang), w))
		}
		return append(out, r.code(n, w)...)
	case *ast.CodeBlock:
		return r.code(n, w)
	case *ast.HTMLBlock:
		var out []string
		for i := 0; i < n.Lines().Len(); i++ {
			seg := n.Lines().At(i)
			out = append(out, truncate(strings.TrimRight(string(seg.Value(r.src)), "\r\n"), w))
		}
		return out
	case *east.Table:
		return r.table(n, w, dim)
	}
	return r.blocks(n, w, dim, false)
}

// code draws a code block behind the dim ┃ gutter, cut at the pane's edge
// rather than wrapped, so its columns stay where the agent put them.
func (r *mdRenderer) code(n ast.Node, w int) []string {
	var out []string
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		l := strings.TrimRight(string(seg.Value(r.src)), "\r\n")
		l = strings.TrimRight(strings.ReplaceAll(l, "\t", "    "), " ")
		if l == "" {
			out = append(out, sDim.Render(" ┃"))
			continue
		}
		out = append(out, truncate(sDim.Render(" ┃")+" "+l, w))
	}
	return out
}

// list draws a list: • at the top level, ◦ below, numbers as the agent
// numbered them, [✓] and [ ] for tasks; a wrapped line hangs under the
// item's text.
func (r *mdRenderer) list(n *ast.List, w int, dim bool) []string {
	var out []string
	num := n.Start
	if num == 0 {
		num = 1
	}
	count := 0
	for it := n.FirstChild(); it != nil; it = it.NextSibling() {
		count++
	}
	numW := len(strconv.Itoa(num + count - 1))
	r.depth++
	defer func() { r.depth-- }()
	first := true
	for it := n.FirstChild(); it != nil; it = it.NextSibling() {
		marker, idim := "•", dim
		switch {
		case n.IsOrdered():
			marker = fmt.Sprintf("%*d%c", numW, num, n.Marker)
			num++
		case r.depth > 1:
			marker = "◦"
		}
		if box, ok := taskBox(it); ok {
			marker = "[ ]"
			if box.IsChecked {
				marker, idim = "[✓]", true
			}
		}
		// A nested list's marker stands where its parent's text starts.
		lead := " " + marker + " "
		if r.depth > 1 {
			lead = marker + " "
		}
		in := r.blocks(it, max(4, w-lipgloss.Width(lead)), idim, n.IsTight)
		if !first && !n.IsTight {
			out = append(out, "")
		}
		first = false
		hang := strings.Repeat(" ", lipgloss.Width(lead))
		if len(in) == 0 {
			out = append(out, sDim.Render(strings.TrimRight(lead, " ")))
			continue
		}
		for i, l := range in {
			switch {
			case i == 0:
				out = append(out, sDim.Render(lead)+l)
			case l == "":
				out = append(out, "")
			default:
				out = append(out, hang+l)
			}
		}
	}
	return out
}

// taskBox is the checkbox a task list item starts with.
func taskBox(item ast.Node) (*east.TaskCheckBox, bool) {
	c := item.FirstChild()
	if c == nil {
		return nil, false
	}
	if c = c.FirstChild(); c == nil {
		return nil, false
	}
	b, ok := c.(*east.TaskCheckBox)
	return b, ok
}

// table draws a GFM table with box lines: header in bold, columns aligned
// as the separator row says. A table wider than w shrinks its widest
// columns and cuts their cells with “…”.
func (r *mdRenderer) table(t *east.Table, w int, dim bool) []string {
	var rows [][]string
	var header int
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		var cells []string
		_, isHead := row.(*east.TableHeader)
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			base := mdRun{bold: isHead, dim: dim}
			cells = append(cells, mdLine(r.runs(c, base), r.osc8))
		}
		rows = append(rows, cells)
		if isHead {
			header = len(rows)
		}
	}
	cols := len(t.Alignments)
	for _, row := range rows {
		cols = max(cols, len(row))
	}
	if cols == 0 {
		return nil
	}
	cw := make([]int, cols)
	for _, row := range rows {
		for i, c := range row {
			cw[i] = max(cw[i], lipgloss.Width(c))
		}
	}
	// 1 indent, the outer bars and 3 cells per column (space, space, bar).
	total := func() int {
		s := 2 + 3*cols
		for _, c := range cw {
			s += c
		}
		return s
	}
	for total() > w {
		wide := 0
		for i, c := range cw {
			if c > cw[wide] {
				wide = i
			}
		}
		if cw[wide] <= 3 {
			break
		}
		cw[wide]--
	}
	rule := func(l, m, rr string) string {
		parts := make([]string, cols)
		for i, c := range cw {
			parts[i] = strings.Repeat("─", c+2)
		}
		return truncate(sDim.Render(" "+l+strings.Join(parts, m)+rr), w)
	}
	bar := sDim.Render("│")
	out := []string{rule("┌", "┬", "┐")}
	for ri, row := range rows {
		var b strings.Builder
		b.WriteString(" " + bar)
		for i := range cw {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			cell = truncate(cell, cw[i])
			pad := cw[i] - lipgloss.Width(cell)
			al := east.AlignLeft
			if i < len(t.Alignments) {
				al = t.Alignments[i]
			}
			switch al {
			case east.AlignRight:
				cell = strings.Repeat(" ", pad) + cell
			case east.AlignCenter:
				cell = strings.Repeat(" ", pad/2) + cell + strings.Repeat(" ", pad-pad/2)
			default:
				cell += strings.Repeat(" ", pad)
			}
			b.WriteString(" " + cell + " " + bar)
		}
		out = append(out, truncate(b.String(), w))
		if ri+1 == header && ri+1 < len(rows) {
			out = append(out, rule("├", "┼", "┤"))
		}
	}
	return append(out, rule("└", "┴", "┘"))
}

// ---- inline ----

// runs flattens a block's inline content into styled runs.
func (r *mdRenderer) runs(n ast.Node, base mdRun) []mdRun {
	var out []mdRun
	r.inline(n, base, &out)
	return out
}

func (r *mdRenderer) emit(out *[]mdRun, base mdRun, s string) {
	if s == "" {
		return
	}
	base.text = s
	*out = append(*out, base)
}

func (r *mdRenderer) literal(seg text.Segment) string {
	v := seg.Value(r.src)
	return string(util.UnescapePunctuations(util.ResolveNumericReferences(util.ResolveEntityNames(v))))
}

func (r *mdRenderer) inline(n ast.Node, base mdRun, out *[]mdRun) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			r.emit(out, base, r.literal(c.Segment))
			switch {
			case c.HardLineBreak():
				*out = append(*out, mdRun{brk: true})
			case c.SoftLineBreak():
				r.emit(out, base, " ")
			}
		case *ast.String:
			r.emit(out, base, string(c.Value))
		case *ast.CodeSpan:
			var b strings.Builder
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if tx, ok := t.(*ast.Text); ok {
					b.Write(tx.Segment.Value(r.src))
				}
			}
			tick := base
			tick.dim = true
			r.emit(out, tick, "`")
			r.emit(out, base, strings.ReplaceAll(b.String(), "\n", " "))
			r.emit(out, tick, "`")
		case *ast.Emphasis:
			b := base
			if c.Level >= 2 {
				b.bold = true
			} else {
				b.italic = true
			}
			r.inline(c, b, out)
		case *east.Strikethrough:
			b := base
			b.strike = true
			r.inline(c, b, out)
		case *ast.Link:
			b := base
			b.under = true
			dest := string(c.Destination)
			if r.osc8 {
				b.link = dest
			}
			from := len(*out)
			r.inline(c, b, out)
			if !r.osc8 {
				if host := linkHost(dest); host != "" && mdPlain((*out)[from:]) != dest {
					d := base
					d.dim = true
					r.emit(out, base, " ")
					r.emit(out, d, "("+host+")")
				}
			}
		case *ast.AutoLink:
			b := base
			b.under = true
			if r.osc8 {
				b.link = string(c.URL(r.src))
			}
			r.emit(out, b, string(c.Label(r.src)))
		case *ast.Image:
			var alt strings.Builder
			for _, run := range r.runs(c, mdRun{}) {
				alt.WriteString(run.text)
			}
			d := base
			d.dim = true
			s := "image " + string(c.Destination)
			if alt.Len() > 0 {
				s += " · " + alt.String()
			}
			r.emit(out, d, s)
		case *ast.RawHTML:
			var b strings.Builder
			for i := 0; i < c.Segments.Len(); i++ {
				seg := c.Segments.At(i)
				b.Write(seg.Value(r.src))
			}
			if t := strings.ToLower(strings.ReplaceAll(b.String(), " ", "")); t == "<br>" || t == "<br/>" {
				*out = append(*out, mdRun{brk: true})
			} else {
				r.emit(out, base, b.String())
			}
		case *east.TaskCheckBox:
			// shown as the item's marker
		default:
			r.inline(c, base, out)
		}
	}
}

// urlRe finds the bare http(s) addresses of plain text (tool output).
var urlRe = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

// linkified draws a plain line in base with its http(s) addresses
// underlined, and clickable where the terminal draws OSC 8; trailing
// punctuation (and a closing bracket nothing opened) is not part of one.
func linkified(line string, base lipgloss.Style, osc8 bool) string {
	locs := urlRe.FindAllStringIndex(line, -1)
	if len(locs) == 0 {
		return base.Render(line)
	}
	var b strings.Builder
	at := 0
	for _, loc := range locs {
		from, to := loc[0], loc[0]+urlLen(line[loc[0]:loc[1]])
		b.WriteString(base.Render(line[at:from]))
		u := base.Underline(true)
		if osc8 {
			u = u.Hyperlink(line[from:to])
		}
		b.WriteString(u.Render(line[from:to]))
		at = to
	}
	b.WriteString(base.Render(line[at:]))
	return b.String()
}

// urlLen is how much of a matched address is the address: without the
// sentence's punctuation after it.
func urlLen(u string) int {
	for len(u) > 0 {
		c := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?", c) >= 0,
			c == ')' && strings.Count(u, "(") < strings.Count(u, ")"),
			c == ']' && strings.Count(u, "[") < strings.Count(u, "]"),
			c == '}' && strings.Count(u, "{") < strings.Count(u, "}"):
			u = u[:len(u)-1]
			continue
		}
		break
	}
	return len(u)
}

func mdPlain(runs []mdRun) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.text)
	}
	return b.String()
}

// linkHost shortens a link's destination to its host ("example.org"), or
// to the address of a mailto: link; an anchor or a relative path has none.
func linkHost(dest string) string {
	u, err := url.Parse(dest)
	if err != nil {
		return ""
	}
	if u.Scheme == "mailto" {
		return u.Opaque
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// render draws the run in its marks.
func (r mdRun) render(osc8 bool) string {
	if r.text == "" {
		return ""
	}
	if !r.bold && !r.italic && !r.under && !r.strike && !r.dim && r.link == "" {
		return r.text
	}
	s := lipgloss.NewStyle().Bold(r.bold).Italic(r.italic).Underline(r.under).Strikethrough(r.strike)
	if r.dim {
		s = s.Foreground(cDim)
	}
	if r.link != "" && osc8 {
		s = s.Hyperlink(r.link)
	}
	return s.Render(r.text)
}

// mdLine draws runs on one line (a table cell): breaks become spaces.
func mdLine(runs []mdRun, osc8 bool) string {
	var b strings.Builder
	for _, r := range runs {
		if r.brk {
			b.WriteByte(' ')
			continue
		}
		b.WriteString(r.render(osc8))
	}
	return b.String()
}

// mdAtom is a word (pieces that touch), a space or a hard break.
type mdAtom struct {
	pieces []mdRun
	width  int
	space  bool
	brk    bool
}

// mdWrap breaks runs into lines of at most w cells at spaces; a word wider
// than a line is cut into lines.
func mdWrap(runs []mdRun, w int, osc8 bool) []string {
	var atoms []mdAtom
	var cur mdAtom
	flush := func() {
		if len(cur.pieces) > 0 {
			atoms = append(atoms, cur)
		}
		cur = mdAtom{}
	}
	for _, r := range runs {
		if r.brk {
			flush()
			atoms = append(atoms, mdAtom{brk: true})
			continue
		}
		rest := r.text
		for rest != "" {
			i := strings.IndexFunc(rest, unicode.IsSpace)
			switch {
			case i < 0:
				p := r
				p.text, rest = rest, ""
				cur.pieces = append(cur.pieces, p)
				cur.width += ansi.StringWidth(p.text)
			case i > 0:
				p := r
				p.text, rest = rest[:i], rest[i:]
				cur.pieces = append(cur.pieces, p)
				cur.width += ansi.StringWidth(p.text)
			default:
				flush()
				p := r
				p.text = " "
				atoms = append(atoms, mdAtom{pieces: []mdRun{p}, width: 1, space: true})
				rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
			}
		}
	}
	flush()

	var lines [][]mdAtom
	var line []mdAtom
	lineW := 0
	var pending *mdAtom
	endLine := func() {
		lines = append(lines, line)
		line, lineW, pending = nil, 0, nil
	}
	add := func(a mdAtom) {
		if pending != nil {
			line, lineW = append(line, *pending), lineW+1
			pending = nil
		}
		line, lineW = append(line, a), lineW+a.width
	}
	for _, a := range atoms {
		switch {
		case a.brk:
			endLine()
		case a.space:
			if lineW > 0 {
				p := a
				pending = &p
			}
		default:
			for _, part := range mdSplitAtom(a, w) {
				need := part.width
				if pending != nil {
					need++
				}
				if lineW > 0 && lineW+need > w {
					endLine()
				}
				add(part)
			}
		}
	}
	if len(line) > 0 || len(lines) == 0 {
		endLine()
	}
	for len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		var b strings.Builder
		for _, a := range l {
			for _, p := range a.pieces {
				b.WriteString(p.render(osc8))
			}
		}
		out[i] = b.String()
	}
	return out
}

// mdSplitAtom cuts a word wider than w into parts of at most w cells.
func mdSplitAtom(a mdAtom, w int) []mdAtom {
	if a.width <= w {
		return []mdAtom{a}
	}
	var parts []mdAtom
	var cur mdAtom
	for _, p := range a.pieces {
		for _, rn := range p.text {
			cwid := ansi.StringWidth(string(rn))
			if cur.width+cwid > w && cur.width > 0 {
				parts = append(parts, cur)
				cur = mdAtom{}
			}
			if n := len(cur.pieces); n > 0 && cur.pieces[n-1].sameMarks(p) {
				cur.pieces[n-1].text += string(rn)
			} else {
				q := p
				q.text = string(rn)
				cur.pieces = append(cur.pieces, q)
			}
			cur.width += cwid
		}
	}
	return append(parts, cur)
}

func (r mdRun) sameMarks(o mdRun) bool {
	r.text, o.text = "", ""
	return r == o
}

// mdReader reads src for mdParser.
func mdReader(src []byte) text.Reader { return text.NewReader(src) }
