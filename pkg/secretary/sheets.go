package secretary

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

const (
	// DefaultLessonsRange is the default A1 range for the Lessons tab.
	DefaultLessonsRange = "Lessons!A1:I"
	// DefaultMetadataRange is the default A1 range for the Metadata tab.
	DefaultMetadataRange = "Metadata!A1:B"
)

// SheetClient abstracts Google Sheets value reads and writes so tests and
// offline builds do not require Google credentials.
type SheetClient interface {
	GetValues(ctx context.Context, spreadsheetID, readRange string) ([][]any, error)
	UpdateValues(ctx context.Context, spreadsheetID, writeRange string, values [][]any) error
}

// GoogleSheetClient implements SheetClient using google.golang.org/api/sheets/v4.
type GoogleSheetClient struct {
	svc *sheets.Service
}

// NewGoogleSheetClient constructs a GoogleSheetClient authenticated via a
// service account credentials JSON file.
func NewGoogleSheetClient(ctx context.Context, credentialsFile string) (*GoogleSheetClient, error) {
	if strings.TrimSpace(credentialsFile) == "" {
		return nil, fmt.Errorf("secretary: google credentials file path is required")
	}
	svc, err := sheets.NewService(ctx,
		option.WithCredentialsFile(credentialsFile),
		option.WithScopes(sheets.SpreadsheetsScope),
	)
	if err != nil {
		return nil, fmt.Errorf("secretary: create sheets service: %w", err)
	}
	return &GoogleSheetClient{svc: svc}, nil
}

// GetValues reads a 2D cell range from spreadsheetID.
func (c *GoogleSheetClient) GetValues(ctx context.Context, spreadsheetID, readRange string) ([][]any, error) {
	if c == nil || c.svc == nil {
		return nil, fmt.Errorf("secretary: uninitialized GoogleSheetClient")
	}
	resp, err := c.svc.Spreadsheets.Values.Get(spreadsheetID, readRange).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("secretary: sheets get %q: %w", readRange, err)
	}
	return resp.Values, nil
}

// UpdateValues writes values into writeRange of spreadsheetID using USER_ENTERED mode.
func (c *GoogleSheetClient) UpdateValues(ctx context.Context, spreadsheetID, writeRange string, values [][]any) error {
	if c == nil || c.svc == nil {
		return fmt.Errorf("secretary: uninitialized GoogleSheetClient")
	}
	vr := &sheets.ValueRange{Values: values}
	_, err := c.svc.Spreadsheets.Values.Update(spreadsheetID, writeRange, vr).
		ValueInputOption("USER_ENTERED").
		Context(ctx).
		Do()
	if err != nil {
		return fmt.Errorf("secretary: sheets update %q: %w", writeRange, err)
	}
	return nil
}

// ExportToSheet writes the folded projection's Lessons and Metadata tabs to
// spreadsheetID via client.
func ExportToSheet(ctx context.Context, client SheetClient, spreadsheetID string, proj *Projection) error {
	if client == nil {
		return fmt.Errorf("secretary: nil sheet client")
	}
	if proj == nil {
		return fmt.Errorf("secretary: nil projection")
	}
	if strings.TrimSpace(spreadsheetID) == "" {
		return fmt.Errorf("secretary: spreadsheet ID is required")
	}

	lessonRows := stringRowsToAny(projectionToStringRows(proj))
	if err := client.UpdateValues(ctx, spreadsheetID, DefaultLessonsRange, lessonRows); err != nil {
		return fmt.Errorf("secretary: export lessons tab: %w", err)
	}

	metaRows := stringRowsToAny(projectionToMetadataRows(proj))
	if err := client.UpdateValues(ctx, spreadsheetID, DefaultMetadataRange, metaRows); err != nil {
		return fmt.Errorf("secretary: export metadata tab: %w", err)
	}
	return nil
}

// ImportFromSheet reads the Lessons and Metadata tabs from spreadsheetID, diffs
// them against singingID's current folded projection, and appends metadata,
// new, or redline events atomically with expectedVersion OCC.
func ImportFromSheet(ctx context.Context, client SheetClient, store *Store, singingID string, expectedVersion int64, actor, spreadsheetID string) ([]Event, error) {
	if client == nil {
		return nil, fmt.Errorf("secretary: nil sheet client")
	}
	if store == nil {
		return nil, fmt.Errorf("secretary: nil store")
	}
	if strings.TrimSpace(spreadsheetID) == "" {
		return nil, fmt.Errorf("secretary: spreadsheet ID is required")
	}

	existing, err := store.ListEvents(ctx, singingID)
	if err != nil {
		return nil, err
	}
	proj, err := Fold(existing)
	if err != nil {
		return nil, err
	}

	var inputs []EventInput

	metaRaw, err := client.GetValues(ctx, spreadsheetID, DefaultMetadataRange)
	if err != nil {
		return nil, fmt.Errorf("secretary: import metadata tab: %w", err)
	}
	if metaPayload, changed, err := diffMetadataRows(proj, anyRowsToStrings(metaRaw)); err != nil {
		return nil, err
	} else if changed {
		in, err := NewEventInput(EventMetadataSet, metaPayload, actor)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, in)
	}

	lessonRaw, err := client.GetValues(ctx, spreadsheetID, DefaultLessonsRange)
	if err != nil {
		return nil, fmt.Errorf("secretary: import lessons tab: %w", err)
	}
	lessonInputs, err := diffStringRowsToEvents(proj, anyRowsToStrings(lessonRaw), actor, "sheets import")
	if err != nil {
		return nil, err
	}
	inputs = append(inputs, lessonInputs...)

	if len(inputs) == 0 {
		return nil, nil
	}
	return store.AppendEvents(ctx, singingID, expectedVersion, inputs)
}

func projectionToMetadataRows(proj *Projection) [][]string {
	rows := [][]string{
		{"key", "value"},
		{"title", proj.Singing.Title},
		{"location", proj.Singing.Location},
		{"classification", string(proj.Singing.Classification)},
		{"start_date", proj.Singing.StartDate},
		{"end_date", proj.Singing.EndDate},
		{"default_book", proj.Singing.DefaultBook},
	}
	for _, k := range slices.Sorted(maps.Keys(proj.Officers)) {
		rows = append(rows, []string{fmt.Sprintf("officer:%s", k), proj.Officers[k]})
	}
	if len(proj.ArrangingComm) > 0 {
		rows = append(rows, []string{"arranging_committee", strings.Join(proj.ArrangingComm, "; ")})
	}
	if len(proj.MemorialDeceased) > 0 {
		rows = append(rows, []string{"memorial_deceased", strings.Join(proj.MemorialDeceased, "; ")})
	}
	if len(proj.MemorialSickShut) > 0 {
		rows = append(rows, []string{"memorial_sick_shut_in", strings.Join(proj.MemorialSickShut, "; ")})
	}
	if len(proj.Resolutions) > 0 {
		rows = append(rows, []string{"resolutions", strings.Join(proj.Resolutions, "; ")})
	}
	for _, k := range slices.Sorted(maps.Keys(proj.Attendance)) {
		rows = append(rows, []string{fmt.Sprintf("attendance:%s", k), strconv.Itoa(proj.Attendance[k])})
	}
	if proj.TotalAttendance != nil {
		rows = append(rows, []string{"total_attendance", strconv.Itoa(*proj.TotalAttendance)})
	}
	if proj.NextYearDate != "" {
		rows = append(rows, []string{"next_year_date", proj.NextYearDate})
	}
	return rows
}

func diffMetadataRows(proj *Projection, rows [][]string) (MetadataPayload, bool, error) {
	var mp MetadataPayload
	changed := false

	for i, row := range rows {
		if len(row) < 2 {
			continue
		}
		k := strings.TrimSpace(row[0])
		v := strings.TrimSpace(row[1])
		if i == 0 && strings.EqualFold(k, "key") {
			continue
		}
		switch {
		case k == "title":
			if v != "" && v != proj.Singing.Title {
				mp.Title = v
				changed = true
			}
		case k == "location":
			if v != "" && v != proj.Singing.Location {
				mp.Location = v
				changed = true
			}
		case k == "classification":
			if v != "" && Classification(v) != proj.Singing.Classification {
				c := Classification(v)
				if err := c.Validate(); err != nil {
					return MetadataPayload{}, false, err
				}
				mp.Classification = c
				changed = true
			}
		case k == "start_date":
			if v != "" && v != proj.Singing.StartDate {
				mp.StartDate = v
				changed = true
			}
		case k == "end_date":
			if v != "" && v != proj.Singing.EndDate {
				mp.EndDate = v
				changed = true
			}
		case k == "default_book":
			if v != "" && v != proj.Singing.DefaultBook {
				mp.DefaultBook = v
				changed = true
			}
		case strings.HasPrefix(k, "officer:"):
			role := strings.TrimSpace(strings.TrimPrefix(k, "officer:"))
			if role != "" && v != proj.Officers[role] {
				if mp.Officers == nil {
					mp.Officers = make(map[string]string)
				}
				mp.Officers[role] = v
				changed = true
			}
		case k == "arranging_committee":
			list := splitSemicolonList(v)
			if !slices.Equal(list, proj.ArrangingComm) {
				mp.ArrangingComm = list
				changed = true
			}
		case k == "memorial_deceased":
			list := splitSemicolonList(v)
			if !slices.Equal(list, proj.MemorialDeceased) {
				mp.MemorialDeceased = list
				changed = true
			}
		case k == "memorial_sick_shut_in":
			list := splitSemicolonList(v)
			if !slices.Equal(list, proj.MemorialSickShut) {
				mp.MemorialSickShut = list
				changed = true
			}
		case k == "resolutions":
			list := splitSemicolonList(v)
			if !slices.Equal(list, proj.Resolutions) {
				mp.Resolutions = list
				changed = true
			}
		case strings.HasPrefix(k, "attendance:"):
			day := strings.TrimSpace(strings.TrimPrefix(k, "attendance:"))
			n, err := strconv.Atoi(v)
			if err != nil {
				return MetadataPayload{}, false, fmt.Errorf("secretary: invalid attendance %q=%q: %w", day, v, err)
			}
			if cur, ok := proj.Attendance[day]; !ok || cur != n {
				if mp.Attendance == nil {
					mp.Attendance = make(map[string]int)
				}
				mp.Attendance[day] = n
				changed = true
			}
		case k == "total_attendance":
			if v == "" {
				continue
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				return MetadataPayload{}, false, fmt.Errorf("secretary: invalid total_attendance %q: %w", v, err)
			}
			if proj.TotalAttendance == nil || *proj.TotalAttendance != n {
				mp.TotalAttendance = &n
				changed = true
			}
		case k == "next_year_date":
			if v != "" && v != proj.NextYearDate {
				mp.NextYearDate = v
				changed = true
			}
		}
	}
	return mp, changed, nil
}

func splitSemicolonList(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ";") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func mapRows[A, B any](rows [][]A, convert func(A) B) iter.Seq[[]B] {
	return func(yield func([]B) bool) {
		for _, row := range rows {
			out := make([]B, len(row))
			for i, value := range row {
				out[i] = convert(value)
			}
			if !yield(out) {
				return
			}
		}
	}
}
func stringRowsToAny(rows [][]string) [][]any {
	return slices.Collect(mapRows(rows, func(s string) any { return s }))
}
func anyRowsToStrings(rows [][]any) [][]string {
	return slices.Collect(mapRows(rows, func(v any) string { return fmt.Sprint(v) }))
}
