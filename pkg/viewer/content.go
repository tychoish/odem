package viewer

import (
	"bytes"
	"slices"
	"strings"

	"github.com/tychoish/odem/pkg/dispatch"
)

// OpSummary describes a Minutes operation for list and form views.
type OpSummary struct {
	Command      string
	Description  string
	Requires     []string
	IsDocument   bool
	NeedsLeader  bool
	NeedsSong    bool
	NeedsSinging bool
	NeedsLocal   bool
	NeedsYear    bool
	NeedsKey     bool
	NeedsWord    bool
}

// HomeView is the view-model for the viewer home page and op filter partial.
type HomeView struct {
	Title    string
	Query    string
	TotalOps int
	Ops      []OpSummary
}

// OpView is the view-model for a single operation's parameter form and result area.
type OpView struct {
	Op         OpSummary
	Name       string
	Song       string
	Years      string
	Limit      int
	Keys       []string
	Localities []string
	Result     *ResultView
}

// ResultView holds structured cards and fallback text produced by running an operation.
type ResultView struct {
	Command     string
	Title       string
	Error       string
	Cards       []ResultCard
	RawMarkdown string
	Count       int
	Truncated   bool
}

// ResultCard represents a single mobile-friendly row/card in query results.
type ResultCard struct {
	Heading string
	Detail  string
	Fields  []CardField
}

// CardField is a label/value attribute displayed inside a ResultCard.
type CardField struct {
	Label string
	Value string
}

// Suggestion represents an autocomplete option returned to HTMX.
type Suggestion struct {
	Value string
	Label string
}

// SuggestionsView is the view-model for HTMX autocomplete dropdowns.
type SuggestionsView struct {
	Kind          string
	TargetInputID string
	Query         string
	Items         []Suggestion
}

func summarizeOp(op dispatch.MinutesOperation) OpSummary {
	reg := op.Registry()
	s := OpSummary{
		Command:     reg.Command,
		Description: reg.Description,
		IsDocument:  reg.IsDocumentOp(),
	}
	if reg.Requires != nil {
		for req := range reg.Requires.Iterator() {
			if req == dispatch.MinutesAppQueryTypeDocumentOutput {
				continue
			}
			s.Requires = append(s.Requires, req.String())
			switch req {
			case dispatch.MinutesAppQueryTypeLeader:
				s.NeedsLeader = true
			case dispatch.MinutesAppQueryTypeSong:
				s.NeedsSong = true
			case dispatch.MinutesAppQueryTypeSinging:
				s.NeedsSinging = true
			case dispatch.MinutesAppQueryTypeLocality:
				s.NeedsLocal = true
			case dispatch.MinutesAppQueryTypeYear:
				s.NeedsYear = true
			case dispatch.MinutesAppQueryTypeKey:
				s.NeedsKey = true
			case dispatch.MinutesAppQueryTypeWord:
				s.NeedsWord = true
			}
		}
		slices.Sort(s.Requires)
	}
	return s
}

func listMessengerOps(filter string) ([]OpSummary, int) {
	q := strings.ToLower(strings.TrimSpace(filter))
	var all []OpSummary
	for op := range dispatch.AllMinutesAppMessengerOps() {
		s := summarizeOp(op)
		all = append(all, s)
	}
	slices.SortFunc(all, func(a, b OpSummary) int {
		return strings.Compare(a.Command, b.Command)
	})
	total := len(all)
	if q == "" {
		return all, total
	}
	var filtered []OpSummary
	for _, s := range all {
		if strings.Contains(strings.ToLower(s.Command), q) || strings.Contains(strings.ToLower(s.Description), q) {
			filtered = append(filtered, s)
		}
	}
	return filtered, total
}

func (h *handlers) parseResultView(command, raw string) ResultView {
	rv := ResultView{
		Command:     command,
		Title:       command,
		RawMarkdown: strings.TrimSpace(raw),
	}
	if rv.RawMarkdown == "" {
		return rv
	}

	lines := strings.Split(rv.RawMarkdown, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.Contains(line, "(cont'd;") {
			continue
		}
		if rv.Title == command && strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "📃") && !strings.HasPrefix(line, "📊") && !strings.HasPrefix(line, "🗝") && !strings.HasPrefix(line, "✋") {
			rv.Title = h.stripMarkdownMarkers(strings.TrimSuffix(line, ":"))
			continue
		}

		card := h.parseCardLine(line)
		if card.Heading != "" || card.Detail != "" || len(card.Fields) > 0 {
			rv.Cards = append(rv.Cards, card)
		}
	}
	rv.Count = len(rv.Cards)
	return rv
}

func (h *handlers) parseCardLine(line string) ResultCard {
	clean := strings.TrimSpace(strings.TrimPrefix(line, "- "))
	clean = h.stripMarkdownMarkers(clean)
	if clean == "" {
		return ResultCard{}
	}

	// Structured "Heading: Detail" lines split neatly into card heading + detail.
	if idx := strings.Index(clean, ": "); idx > 0 && idx < 80 {
		head := strings.TrimSpace(clean[:idx])
		rest := strings.TrimSpace(clean[idx+2:])
		var fields []CardField
		for _, part := range strings.Split(rest, "; ") {
			part = strings.TrimSpace(part)
			if k, v, ok := strings.Cut(part, ": "); ok && k != "" && v != "" {
				fields = append(fields, CardField{Label: k, Value: v})
			}
		}
		if len(fields) > 0 {
			return ResultCard{Heading: head, Fields: fields}
		}
		return ResultCard{Heading: head, Detail: rest}
	}

	return ResultCard{Heading: clean}
}

// stripMarkdownMarkers preserves the ordered cleanup used by messenger output.
// Compact in place so removing a marker can expose a match for the next pass.
func (h *handlers) stripMarkdownMarkers(s string) string {
	buf := []byte(s)
	for _, rule := range []struct{ old, replacement string }{
		{"**", ""}, {"__", ""}, {"`", ""}, {"*", ""},
		{" _", " "}, {"_ ", " "},
	} {
		write := 0
		for read := 0; read < len(buf); {
			if bytes.HasPrefix(buf[read:], []byte(rule.old)) {
				write += copy(buf[write:], rule.replacement)
				read += len(rule.old)
			} else {
				buf[write] = buf[read]
				write++
				read++
			}
		}
		buf = buf[:write]
	}
	return strings.Join(strings.Fields(strings.Trim(string(buf), "_")), " ")
}
