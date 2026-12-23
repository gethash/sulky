package attention

import (
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Limits of an outline: a turn lists at most OutlineMaxHeadings headings
// (OutlineTurn.MoreHeadings counts the rest), of levels 1 to
// OutlineMaxLevel, and quotes the first line of its prompt up to
// OutlinePromptRunes.
const (
	OutlineMaxHeadings = 8
	OutlineMaxLevel    = 3
	OutlinePromptRunes = 200
)

// OutlineTurn is one turn of a session as the outline lists it: the
// person's prompt (or a run the agent started itself) and the agent's own
// headings in its messages. Numbers count turns the way session.context_history
// does: the finished turns are 1..n in seq order, the running one is n+1.
type OutlineTurn struct {
	Number int `json:"number"`
	// PromptSeq is the prompt's entry (0: the turn has none, Self).
	PromptSeq int64 `json:"prompt_seq,omitempty"`
	// EndSeq is the envelope that ended the turn (0 while it runs).
	EndSeq int64 `json:"end_seq,omitempty"`
	// StartedAt and EndedAt are unix ms, as an entry's ts (EndedAt 0 while
	// the turn runs).
	StartedAt int64 `json:"started_at,omitempty"`
	EndedAt   int64 `json:"ended_at,omitempty"`
	// Prompt is the first non-empty line of the prompt, cut to
	// OutlinePromptRunes with an ellipsis.
	Prompt string `json:"prompt,omitempty"`
	// From is the planning agent that sent the prompt (nil: the person).
	From *EntryFrom `json:"from,omitempty"`
	// SelfStarted: the agent started the run itself, no prompt began it.
	// (Not "self": a generated Swift client cannot have such a property.)
	SelfStarted bool `json:"self_started,omitempty"`
	// Failed: the turn had an error entry or ended with a stop reason that
	// is no plain end (cancelled, refusal, a limit).
	Failed bool `json:"failed,omitempty"`
	// Waiting: a permission request of the running turn that nobody has
	// answered yet. Never set on a finished turn.
	Waiting bool `json:"waiting,omitempty"`
	// Files the turn's edits named (the daemon adds the files only shell
	// calls wrote, as session.context_history has them).
	Files int `json:"files,omitempty"`
	// Headings are the agent's own markdown headings of levels 1 to
	// OutlineMaxLevel in the turn's messages, at most OutlineMaxHeadings;
	// MoreHeadings counts those left out.
	Headings     []OutlineHeading `json:"headings,omitempty"`
	MoreHeadings int              `json:"more_headings,omitempty"`
}

// OutlineHeading is one heading of an agent message.
type OutlineHeading struct {
	// Seq is the message entry that holds it.
	Seq   int64 `json:"seq"`
	Level int   `json:"level"`
	// Text is the heading in plain words, inline markdown taken off.
	Text string `json:"text"`
	// Index is the heading's position among all headings of the message's
	// top level (any level, none inside a quote or list), counted from 0, so
	// a client finds it in the message it renders.
	Index int `json:"index"`
}

// outlineParser reads CommonMark; only the block structure matters here
// (fences, setext and ATX headings), so no extension is needed. A parser is
// safe for concurrent use.
var outlineParser = goldmark.New().Parser()

// Outline lists the turns of a session with their prompts and headings.
// turns are the finished turns (TranscriptBuilder.Turns) and open the
// running one, if any (TranscriptBuilder.OpenTurn); the spans of the log
// they name, not the prompt and turn_end entries, cut the turns, because a
// turn can end without a turn_end entry (an error answer, a cancelled run
// of the agent's own) and a prompt can be cut off by a restart without ever
// becoming one. So the numbers agree with the store's turns. entries are
// the transcript's, in seq order; only prompts, the agent's own messages,
// errors, turn ends, permissions and decisions are read. Messages,
// thoughts and calls of subagents are skipped.
func Outline(entries []Entry, turns []Turn, open *Turn) []OutlineTurn {
	type span struct {
		from, to int64 // seqs, to 0: open
	}
	out := make([]OutlineTurn, 0, len(turns)+1)
	spans := make([]span, 0, len(turns)+1)
	prevEnd := int64(0)
	for i, t := range turns {
		from := t.StartSeq
		if from == 0 {
			from = prevEnd + 1
		}
		spans = append(spans, span{from, t.Seq})
		out = append(out, OutlineTurn{Number: i + 1, EndSeq: t.Seq, StartedAt: t.StartedAt, EndedAt: t.TS, Files: t.Files})
		prevEnd = t.Seq
	}
	if open != nil {
		spans = append(spans, span{open.StartSeq, 0})
		out = append(out, OutlineTurn{Number: len(turns) + 1, StartedAt: open.StartedAt, Files: open.Files})
	}
	if len(out) == 0 {
		return out
	}
	var (
		cur   int
		heads [][]OutlineHeading // all headings of each turn, before the cap
		asks  []int64            // the running turn's permission requests nobody answered
	)
	heads = make([][]OutlineHeading, len(out))
	for i := range entries {
		e := &entries[i]
		for cur < len(spans) && spans[cur].to != 0 && e.Seq > spans[cur].to {
			cur++
			asks = nil
		}
		if cur == len(spans) {
			break
		}
		if e.Seq < spans[cur].from {
			continue
		}
		t := &out[cur]
		switch e.Kind {
		case KindPrompt:
			if t.PromptSeq == 0 {
				t.PromptSeq, t.Prompt, t.From = e.Seq, promptLine(e.Text, OutlinePromptRunes), e.From
			}
		case KindMessage:
			if e.Subagent == "" && e.Parent == "" {
				heads[cur] = append(heads[cur], messageHeadings(e.Seq, e.Text)...)
			}
		case KindError:
			t.Failed = true
		case KindTurnEnd:
			switch strings.TrimSpace(e.Text) {
			case "", "end_turn", "self-started":
			default:
				t.Failed = true
			}
		case KindPermission:
			asks = append(asks, e.Seq)
		case KindDecision:
			asks = answered(asks, e)
		}
		if spans[cur].to == 0 {
			t.Waiting = len(asks) > 0
		}
	}
	for i := range out {
		t := &out[i]
		t.SelfStarted = t.PromptSeq == 0
		if h := heads[i]; len(h) > 0 {
			t.Headings = h[:min(len(h), OutlineMaxHeadings)]
			t.MoreHeadings = len(h) - len(t.Headings)
		}
	}
	return out
}

// answered removes from the open permission requests the one a decision
// answers: the request it names (<session>:<seq>), else the earliest. The
// harness's own reviewer answers none of sulky's (as in the app's
// TurnSummary.unanswered).
func answered(open []int64, d *Entry) []int64 {
	if d.DecidedBy == DecidedByReviewer {
		return open
	}
	if i := strings.LastIndexByte(d.Approval, ':'); i >= 0 {
		var seq int64
		ok := i+1 < len(d.Approval)
		for _, c := range d.Approval[i+1:] {
			if c < '0' || c > '9' {
				ok = false
				break
			}
			seq = seq*10 + int64(c-'0')
		}
		if ok {
			out := open[:0]
			for _, s := range open {
				if s != seq {
					out = append(out, s)
				}
			}
			return out
		}
	}
	if len(open) > 0 {
		return open[1:]
	}
	return open
}

// promptLine is the first non-empty line of s, cut to max runes with an
// ellipsis.
func promptLine(s string, max int) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if utf8.RuneCountInString(l) > max {
			r := []rune(l)
			return strings.TrimRight(string(r[:max-1]), " ") + "…"
		}
		return l
	}
	return ""
}

// messageHeadings returns the headings of levels 1 to OutlineMaxLevel that
// stand at the top level of a markdown message. Parsing the blocks, not
// scanning for "#", leaves out what a code fence holds.
func messageHeadings(seq int64, md string) []OutlineHeading {
	if !strings.ContainsAny(md, "#=-") {
		return nil // no ATX mark and no setext underline
	}
	src := []byte(md)
	doc := outlineParser.Parse(text.NewReader(src))
	var out []OutlineHeading
	idx := 0
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok {
			continue
		}
		i := idx
		idx++
		if h.Level > OutlineMaxLevel {
			continue
		}
		var sb strings.Builder
		plainText(&sb, h, src)
		if t := strings.Join(strings.Fields(sb.String()), " "); t != "" {
			out = append(out, OutlineHeading{Seq: seq, Level: h.Level, Text: t, Index: i})
		}
	}
	return out
}

// plainText writes the words of an inline tree without its markup.
func plainText(sb *strings.Builder, n ast.Node, src []byte) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			sb.Write(util.ResolveEntityNames(util.UnescapePunctuations(c.Segment.Value(src))))
			if c.SoftLineBreak() || c.HardLineBreak() {
				sb.WriteByte(' ')
			}
		case *ast.String:
			sb.Write(c.Value)
		case *ast.AutoLink:
			sb.Write(c.Label(src))
		case *ast.RawHTML:
		default:
			plainText(sb, c, src)
		}
	}
}
