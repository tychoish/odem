package secretary

import (
	"cmp"
	"encoding/json"
	"fmt"
	"github.com/tychoish/fun/strut"
	"maps"
	"slices"
	"strings"
	"time"
)

// SubmissionBundle packages canonical Sacred Harp minutes text together with
// structured metadata and audit counts for archival or submission hooks.
type SubmissionBundle struct {
	SingingID       string            `json:"singing_id"`
	Title           string            `json:"title"`
	Location        string            `json:"location"`
	Classification  Classification    `json:"classification"`
	StartDate       string            `json:"start_date"`
	EndDate         string            `json:"end_date,omitempty"`
	Version         int64             `json:"version"`
	EventCount      int               `json:"event_count"`
	RedlineCount    int               `json:"redline_count"`
	TombstoneCount  int               `json:"tombstone_count"`
	LessonCount     int               `json:"lesson_count"`
	Finalized       bool              `json:"finalized"`
	MinutesText     string            `json:"minutes_text"`
	Officers        map[string]string `json:"officers,omitempty"`
	Attendance      map[string]int    `json:"attendance,omitempty"`
	TotalAttendance *int              `json:"total_attendance,omitempty"`
	Resolutions     []string          `json:"resolutions,omitempty"`
	GeneratedAt     time.Time         `json:"generated_at"`
}

// FormatMinutesText renders proj into canonical Sacred Harp minutes text
// compatible with fasolaminutes_parsing (strict 3-line header, officers,
// session blocks, memorial/business/resolutions, and attendance).
func FormatMinutesText(proj *Projection) (string, error) {
	if proj == nil {
		return "", fmt.Errorf("secretary: nil projection")
	}
	var b strings.Builder

	// Strict 3-line header: Name, Location, Date(s).
	b.WriteString(strings.TrimSpace(proj.Singing.Title))
	b.WriteByte('\n')
	b.WriteString(strings.TrimSpace(proj.Singing.Location))
	b.WriteByte('\n')
	b.WriteString(formatSingingDates(proj.Singing.StartDate, proj.Singing.EndDate))
	b.WriteString("\n\n")

	// Officers block.
	if len(proj.Officers) > 0 {
		b.WriteString("Officers: ")
		keys := orderedOfficerKeys(proj.Officers)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %s", k, proj.Officers[k]))
		}
		b.WriteString(strings.Join(parts, "; "))
		b.WriteString(".\n")
	}
	if len(proj.ArrangingComm) > 0 {
		b.WriteString("Arranging Committee: ")
		b.WriteString(strings.Join(proj.ArrangingComm, ", "))
		b.WriteString(".\n")
	}
	if len(proj.Officers) > 0 || len(proj.ArrangingComm) > 0 {
		b.WriteByte('\n')
	}

	// Session blocks.
	for i, sess := range proj.Sessions {
		showHeading := (proj.Singing.Classification != ClassRegular && proj.Singing.Classification != ClassPractice) || len(proj.Sessions) > 1 || (sess.Name != "" && sess.Name != "Main")
		if showHeading {
			heading := strings.ToUpper(sess.Name)
			if !strings.Contains(heading, "SESSION") {
				heading += " SESSION"
			}
			b.WriteString(heading)
			if sess.Date != "" {
				b.WriteString(" (")
				b.WriteString(formatSingleDate(sess.Date))
				b.WriteByte(')')
			}
			b.WriteByte('\n')
		}

		for _, e := range sess.Entries {
			switch e.Type {
			case EventLessonRecorded:
				if e.Lesson == nil {
					continue
				}
				b.WriteString(formatLessonLine(*e.Lesson, proj.Singing.DefaultBook))
				b.WriteByte('\n')
			case EventBreakRecorded:
				if e.Break == nil {
					continue
				}
				b.WriteString(formatBreakLine(*e.Break))
				b.WriteByte('\n')
			case EventNoteAdded:
				if e.Note == nil {
					continue
				}
				if e.Note.Category != "" {
					b.WriteString(strings.ToUpper(e.Note.Category))
					b.WriteString(": ")
				}
				b.WriteString(e.Note.Text)
				b.WriteByte('\n')
			}
		}

		if i < len(proj.Sessions)-1 {
			b.WriteByte('\n')
		}
	}

	// Memorial list, resolutions, attendance, next year.
	hasFooter := len(proj.MemorialDeceased) > 0 ||
		len(proj.MemorialSickShut) > 0 ||
		len(proj.Resolutions) > 0 ||
		len(proj.Attendance) > 0 ||
		proj.TotalAttendance != nil ||
		proj.NextYearDate != ""
	if hasFooter && len(proj.Sessions) > 0 {
		b.WriteByte('\n')
	}

	if len(proj.MemorialDeceased) > 0 {
		b.WriteString("MEMORIAL LESSON\n")
		b.WriteString("Deceased: ")
		b.WriteString(strings.Join(proj.MemorialDeceased, ", "))
		b.WriteString(".\n")
	}
	if len(proj.MemorialSickShut) > 0 {
		b.WriteString("Sick and Shut-In: ")
		b.WriteString(strings.Join(proj.MemorialSickShut, ", "))
		b.WriteString(".\n")
	}
	if len(proj.Resolutions) > 0 {
		b.WriteString("RESOLUTIONS\n")
		for _, r := range proj.Resolutions {
			b.WriteString("- ")
			b.WriteString(r)
			b.WriteByte('\n')
		}
	}
	if len(proj.Attendance) > 0 {
		b.WriteString("Attendance: ")
		keys := slices.Sorted(maps.Keys(proj.Attendance))
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %d", k, proj.Attendance[k]))
		}
		b.WriteString(strings.Join(parts, ", "))
		b.WriteString(".\n")
	}
	if proj.TotalAttendance != nil {
		fmt.Fprintf(&b, "Total Attendance: %d.\n", *proj.TotalAttendance)
	}
	if proj.NextYearDate != "" {
		fmt.Fprintf(&b, "Next Singing: %s.\n", proj.NextYearDate)
	}

	return strut.JOIN.WithConcat().Strings(strings.TrimRight(b.String(), "\n"), "\n"), nil
}

// BuildSubmissionBundle builds a structured submission manifest combining
// canonical minutes text with event/redline summary counts.
func BuildSubmissionBundle(proj *Projection, events []Event) (*SubmissionBundle, error) {
	if proj == nil {
		return nil, fmt.Errorf("secretary: nil projection")
	}
	text, err := FormatMinutesText(proj)
	if err != nil {
		return nil, err
	}
	lessonCount := 0
	for _, e := range proj.Entries {
		if e.Type == EventLessonRecorded {
			lessonCount++
		}
	}
	eventCount := proj.EventCount
	if len(events) > 0 {
		eventCount = len(events)
	}
	generatedAt := time.Now().UTC().Truncate(time.Second)
	if len(events) > 0 {
		last := events[len(events)-1].CreatedAt
		if !last.IsZero() {
			generatedAt = last.UTC()
		}
	}
	return &SubmissionBundle{
		SingingID:       proj.Singing.ID,
		Title:           proj.Singing.Title,
		Location:        proj.Singing.Location,
		Classification:  proj.Singing.Classification,
		StartDate:       proj.Singing.StartDate,
		EndDate:         proj.Singing.EndDate,
		Version:         proj.Version,
		EventCount:      eventCount,
		RedlineCount:    proj.RedlineCount,
		TombstoneCount:  proj.TombstoneCount,
		LessonCount:     lessonCount,
		Finalized:       proj.Finalized,
		MinutesText:     text,
		Officers:        maps.Clone(proj.Officers),
		Attendance:      maps.Clone(proj.Attendance),
		TotalAttendance: proj.TotalAttendance,
		Resolutions:     slices.Clone(proj.Resolutions),
		GeneratedAt:     generatedAt,
	}, nil
}

// FormatSubmissionJSON marshals bundle as indented JSON with a trailing newline.
func FormatSubmissionJSON(bundle *SubmissionBundle) ([]byte, error) {
	if bundle == nil {
		return nil, fmt.Errorf("secretary: nil submission bundle")
	}
	b, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("secretary: marshal submission bundle: %w", err)
	}
	return append(b, '\n'), nil
}

func formatLessonLine(l LessonPayload, defaultBook string) string {
	leader := l.Leader
	if len(l.CoLeaders) > 0 {
		all := append([]string{l.Leader}, l.CoLeaders...)
		if len(all) == 2 {
			leader = strut.JOIN.With(" and ").Strings(all[0], all[1])
		} else {
			leader = strut.JOIN.With(", and ").Strings(strings.Join(all[:len(all)-1], ", "), all[len(all)-1])
		}
	}
	ref := cmp.Or(l.Page, l.SongTitle)
	if l.Book != "" && defaultBook != "" && !strings.EqualFold(l.Book, defaultBook) {
		ref += strut.JOIN.WithConcat().Strings(" (", l.Book, ")")
	}
	line := fmt.Sprintf("%s, %s", leader, ref)
	if l.InMemory != "" {
		line += fmt.Sprintf(" (in memory of %s)", l.InMemory)
	}
	if l.Notes != "" {
		line += strut.JOIN.WithConcat().Strings(" [", l.Notes, "]")
	}
	return strut.JOIN.WithConcat().Strings(line, ".")
}

func formatBreakLine(br BreakPayload) string {
	label := strings.TrimSpace(br.Label)
	switch br.Kind {
	case BreakRecess:
		label = cmp.Or(label, "RECESS")
	case BreakDinner:
		label = cmp.Or(label, "DINNER")
	case BreakMemorial:
		label = cmp.Or(label, "MEMORIAL LESSON")
	case BreakBusiness:
		label = cmp.Or(label, "BUSINESS MEETING")
	case BreakOpeningPrayer:
		label = cmp.Or(label, "OPENING PRAYER")
	case BreakClosingPrayer:
		label = cmp.Or(label, "CLOSING PRAYER")
	default:
		label = cmp.Or(label, "BREAK")
	}
	line := strings.ToUpper(label)
	if br.Leader != "" {
		line += strut.JOIN.WithConcat().Strings(" - ", br.Leader)
	}
	if br.Notes != "" {
		line += strut.JOIN.WithConcat().Strings(" (", br.Notes, ")")
	}
	return strut.JOIN.WithConcat().Strings(line, ".")
}

func orderedOfficerKeys(officers map[string]string) []string {
	priority := map[string]int{
		"chair":         1,
		"chairman":      1,
		"president":     1,
		"vice chair":    2,
		"vice-chair":    2,
		"vice-chairman": 2,
		"secretary":     3,
		"treasurer":     4,
	}
	keys := slices.SortedFunc(maps.Keys(officers), func(a, b string) int {
		pa := priority[strings.ToLower(a)]
		if pa == 0 {
			pa = 100
		}
		pb := priority[strings.ToLower(b)]
		if pb == 0 {
			pb = 100
		}
		if pa != pb {
			return cmp.Compare(pa, pb)
		}
		return strings.Compare(a, b)
	})
	return keys
}

func formatSingingDates(start, end string) string {
	s, err := time.Parse(time.DateOnly, start)
	if err != nil {
		if end != "" && end != start {
			return strut.JOIN.With(" - ").Strings(start, end)
		}
		return start
	}
	if end == "" || end == start {
		return s.Format("Monday, January 2, 2006")
	}
	e, err := time.Parse(time.DateOnly, end)
	if err != nil {
		return strut.JOIN.With(" - ").Strings(start, end)
	}
	if s.Year() == e.Year() && s.Month() == e.Month() {
		return fmt.Sprintf("%s %d-%d, %d", s.Format("January"), s.Day(), e.Day(), s.Year())
	}
	return fmt.Sprintf("%s - %s", s.Format("January 2, 2006"), e.Format("January 2, 2006"))
}

func formatSingleDate(d string) string {
	t, err := time.Parse(time.DateOnly, d)
	if err != nil {
		return d
	}
	return t.Format("Monday, January 2, 2006")
}
