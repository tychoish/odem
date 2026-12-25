package secretary

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

var csvHeader = []string{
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

// ExportCSV writes the folded singing projection as a flat normalized CSV table
// suitable for proofreading, archival, or round-trip import via ImportCSV.
func ExportCSV(w io.Writer, proj *Projection) error {
	if proj == nil {
		return fmt.Errorf("secretary: nil projection")
	}
	cw := csv.NewWriter(w)
	rows := projectionToStringRows(proj)
	for _, row := range rows {
		if err := cw.Write(row); err != nil {
			return fmt.Errorf("secretary: write csv row: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("secretary: flush csv: %w", err)
	}
	return nil
}

// ImportCSV reads rows from r, diffs them against the current folded state of
// singingID, and appends new or redline events atomically with expectedVersion
// optimistic concurrency control.
func ImportCSV(ctx context.Context, store *Store, singingID string, expectedVersion int64, actor string, r io.Reader) ([]Event, error) {
	if store == nil {
		return nil, fmt.Errorf("secretary: nil store")
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("secretary: read csv: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	existing, err := store.ListEvents(ctx, singingID)
	if err != nil {
		return nil, err
	}
	proj, err := Fold(existing)
	if err != nil {
		return nil, err
	}

	inputs, err := diffStringRowsToEvents(proj, rows, actor, "csv import")
	if err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	return store.AppendEvents(ctx, singingID, expectedVersion, inputs)
}

func projectionToStringRows(proj *Projection) [][]string {
	rows := make([][]string, 0, len(proj.Entries)+1)
	rows = append(rows, slices.Clone(csvHeader))
	for _, e := range proj.Entries {
		rows = append(rows, entryToStringRow(e))
	}
	return rows
}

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
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func splitLeaders(raw string) (string, []string) {
	parts := strings.Split(raw, ";")
	var cleaned []string
	for _, p := range parts {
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
