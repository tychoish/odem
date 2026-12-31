package secretary

import (
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
)

func projectionRows(proj *Projection) iter.Seq[[]string] {
	return func(yield func([]string) bool) {
		if !yield(tableHeader()) {
			return
		}
		for _, entry := range proj.Entries {
			if !yield(entryToStringRow(entry)) {
				return
			}
		}
	}
}
func projectionToStringRows(proj *Projection) [][]string { return slices.Collect(projectionRows(proj)) }

func entryToStringRow(e Entry) []string {
	seqStr := strconv.FormatInt(e.SequenceNumber, 10)
	redlinedStr := "false"
	if e.Redlined {
		redlinedStr = "true"
	}

	switch e.Type {
	case EventLessonRecorded:
		if e.Lesson == nil {
			return []string{e.Session, seqStr, "lesson", "", "", "", "", "", redlinedStr}
		}
		leader := e.Lesson.Leader
		if len(e.Lesson.CoLeaders) > 0 {
			leader = strings.Join(append([]string{e.Lesson.Leader}, e.Lesson.CoLeaders...), "; ")
		}
		return []string{
			e.Session,
			seqStr,
			"lesson",
			leader,
			e.Lesson.Book,
			e.Lesson.Page,
			e.Lesson.SongTitle,
			e.Lesson.Notes,
			redlinedStr,
		}
	case EventBreakRecorded:
		if e.Break == nil {
			return []string{e.Session, seqStr, "break", "", "", "", "", "", redlinedStr}
		}
		return []string{
			e.Session,
			seqStr,
			"break",
			e.Break.Leader,
			"",
			string(e.Break.Kind),
			e.Break.Label,
			e.Break.Notes,
			redlinedStr,
		}
	case EventNoteAdded:
		if e.Note == nil {
			return []string{e.Session, seqStr, "note", "", "", "", "", "", redlinedStr}
		}
		return []string{
			e.Session,
			seqStr,
			"note",
			"",
			"",
			"",
			e.Note.Category,
			e.Note.Text,
			redlinedStr,
		}
	default:
		return []string{e.Session, seqStr, string(e.Type), "", "", "", "", "", redlinedStr}
	}
}

func diffStringRowsToEvents(proj *Projection, rows [][]string, actor, reason string) ([]EventInput, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	colIdx := make(map[string]int, len(rows[0]))
	for i, h := range rows[0] {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	if _, ok := colIdx["kind"]; !ok {
		return nil, fmt.Errorf("secretary: missing required column %q", "kind")
	}

	cell := func(row []string, name string) string {
		i, ok := colIdx[name]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	bySeq := make(map[int64]Entry, len(proj.Entries))
	for _, e := range proj.Entries {
		bySeq[e.SequenceNumber] = e
	}

	var inputs []EventInput
	for rowNum, row := range rows[1:] {
		if isBlankRow(row) {
			continue
		}
		kind := strings.ToLower(cell(row, "kind"))
		session := cell(row, "session")
		seqStr := cell(row, "seq")
		leaderRaw := cell(row, "leader")
		book := cell(row, "book")
		page := cell(row, "page")
		songTitle := cell(row, "song_title")
		notes := cell(row, "notes")

		var seq int64
		if seqStr != "" {
			parsed, err := strconv.ParseInt(seqStr, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("secretary: row %d invalid seq %q: %w", rowNum+2, seqStr, err)
			}
			seq = parsed
		}

		existing, hasExisting := bySeq[seq]

		switch kind {
		case "lesson":
			leader, coLeaders := splitLeaders(leaderRaw)
			if book == "" {
				book = proj.Singing.DefaultBook
			}
			payload := LessonPayload{
				Session:   session,
				Leader:    leader,
				CoLeaders: coLeaders,
				Book:      book,
				Page:      page,
				SongTitle: songTitle,
				Notes:     notes,
			}
			if hasExisting && existing.Type == EventLessonRecorded {
				if existing.Lesson != nil && lessonsEqual(*existing.Lesson, payload) {
					continue
				}
				in, err := NewRedlineInput(seq, EventLessonRecorded, false, reason, payload, actor)
				if err != nil {
					return nil, err
				}
				inputs = append(inputs, in)
			} else {
				in, err := NewEventInput(EventLessonRecorded, payload, actor)
				if err != nil {
					return nil, err
				}
				inputs = append(inputs, in)
			}

		case "break":
			bk := BreakKind(strings.ToLower(page))
			if bk == "" {
				bk = BreakOther
			}
			if err := bk.Validate(); err != nil {
				return nil, fmt.Errorf("secretary: row %d: %w", rowNum+2, err)
			}
			payload := BreakPayload{
				Session: session,
				Kind:    bk,
				Label:   songTitle,
				Leader:  leaderRaw,
				Notes:   notes,
			}
			if hasExisting && existing.Type == EventBreakRecorded {
				if existing.Break != nil && breaksEqual(*existing.Break, payload) {
					continue
				}
				in, err := NewRedlineInput(seq, EventBreakRecorded, false, reason, payload, actor)
				if err != nil {
					return nil, err
				}
				inputs = append(inputs, in)
			} else {
				in, err := NewEventInput(EventBreakRecorded, payload, actor)
				if err != nil {
					return nil, err
				}
				inputs = append(inputs, in)
			}

		case "note":
			payload := NotePayload{
				Session:  session,
				Category: songTitle,
				Text:     notes,
			}
			if hasExisting && existing.Type == EventNoteAdded {
				if existing.Note != nil && notesEqual(*existing.Note, payload) {
					continue
				}
				in, err := NewRedlineInput(seq, EventNoteAdded, false, reason, payload, actor)
				if err != nil {
					return nil, err
				}
				inputs = append(inputs, in)
			} else {
				in, err := NewEventInput(EventNoteAdded, payload, actor)
				if err != nil {
					return nil, err
				}
				inputs = append(inputs, in)
			}

		default:
			return nil, fmt.Errorf("secretary: row %d unknown kind %q", rowNum+2, kind)
		}
	}
	return inputs, nil
}

func isBlankRow(row []string) bool {
	return !slices.ContainsFunc(row, func(c string) bool { return strings.TrimSpace(c) != "" })
}

func splitLeaders(raw string) (string, []string) {
	var cleaned []string
	for p := range strings.SplitSeq(raw, ";") {
		if t := strings.TrimSpace(p); t != "" {
			cleaned = append(cleaned, t)
		}
	}
	if len(cleaned) == 0 {
		return "", nil
	}
	if len(cleaned) == 1 {
		return cleaned[0], nil
	}
	return cleaned[0], cleaned[1:]
}

func lessonsEqual(a, b LessonPayload) bool {
	return a.Session == b.Session &&
		a.Leader == b.Leader &&
		slices.Equal(a.CoLeaders, b.CoLeaders) &&
		a.Book == b.Book &&
		a.Page == b.Page &&
		a.SongTitle == b.SongTitle &&
		a.Notes == b.Notes
}

func breaksEqual(a, b BreakPayload) bool {
	return a.Session == b.Session &&
		a.Kind == b.Kind &&
		a.Label == b.Label &&
		a.Leader == b.Leader &&
		a.Notes == b.Notes
}

func notesEqual(a, b NotePayload) bool {
	return a.Session == b.Session &&
		a.Category == b.Category &&
		a.Text == b.Text
}

func tableHeader() []string {
	return []string{
		"session",
		"seq",
		"kind",
		"leader",
		"book",
		"page",
		"song_title",
		"notes",
		"redlined",
	}
}
