package secretarycli

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/home"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/secretary"
)

// SecretaryCmd manages event-sourced Sacred Harp singing minutes.
type SecretaryCmd struct {
	New     SecretaryNewCmd     `cmd:"new" help:"create a new singing event stream"`
	List    SecretaryListCmd    `cmd:"list" help:"list recorded singings"`
	Log     SecretaryLogCmd     `cmd:"log" help:"append a lesson, break, session, note, metadata update, or finalize event"`
	Redline SecretaryRedlineCmd `cmd:"redline" help:"amend or tombstone an existing event by sequence number"`
	Show    SecretaryShowCmd    `cmd:"show" help:"show current projection or audit trail for a singing"`
	Export  SecretaryExportCmd  `cmd:"export" help:"export a singing projection to CSV or Google Sheets"`
	Import  SecretaryImportCmd  `cmd:"import" help:"import CSV or Google Sheets edits as new or redline events"`
	Format  SecretaryFormatCmd  `cmd:"format" help:"render canonical Sacred Harp minutes text or submission JSON"`
}

func (s *SecretaryCmd) CommandAliases() map[string]string {
	return map[string]string{
		"ls":  "list",
		"rl":  "redline",
		"fmt": "format",
	}
}

func (s *SecretaryCmd) Run(context.Context) error {
	return flag.ErrHelp
}

type SecretaryNewCmd struct {
	DB           string `flag:"db" help:"override secretary SQLite database path"`
	ID           string `flag:"id" help:"optional explicit singing ID"`
	Title        string `flag:"title" required:"true" help:"singing name/title"`
	Location     string `flag:"location" help:"singing location"`
	Class        string `flag:"class" default:"all_day" enum:"regular,practice,all_day,convention" help:"singing classification"`
	Date         string `flag:"date" required:"true" help:"start date (YYYY-MM-DD)"`
	EndDate      string `flag:"end-date" help:"end date (YYYY-MM-DD) for multi-day conventions"`
	Book         string `flag:"book" help:"default tune book (defaults to config secretary.default_book)"`
	CalendarRule string `flag:"calendar-rule" help:"optional calendar rule ID"`
	Actor        string `flag:"actor" help:"actor/secretary name recorded on the event"`
	JSON         bool   `flag:"json" help:"print created singing as JSON"`
}

func (c *SecretaryNewCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	sg, err := st.CreateSinging(ctx, secretary.Singing{
		ID:             c.ID,
		Title:          c.Title,
		Location:       c.Location,
		Classification: secretary.Classification(c.Class),
		StartDate:      c.Date,
		EndDate:        c.EndDate,
		CalendarRuleID: c.CalendarRule,
		DefaultBook:    cmp.Or(c.Book, conf.Secretary.DefaultBook),
	}, c.Actor)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(os.Stdout, sg)
	}
	if _, err := fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%s\n", sg.ID, sg.Classification, sg.StartDate, sg.Title); err != nil {
		return err
	}
	return nil
}

type SecretaryListCmd struct {
	DB   string `flag:"db" help:"override secretary SQLite database path"`
	JSON bool   `flag:"json" help:"print singings as JSON"`
}

func (c *SecretaryListCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	list, err := st.ListSingings(ctx)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(os.Stdout, list)
	}
	for _, sg := range list {
		if _, err := fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%s\n", sg.ID, sg.Classification, sg.StartDate, sg.Title); err != nil {
			return err
		}
	}
	return nil
}

type SecretaryLogCmd struct {
	DB              string `flag:"db" help:"override secretary SQLite database path"`
	Singing         string `flag:"singing" required:"true" help:"singing ID"`
	Kind            string `flag:"kind" default:"lesson" enum:"lesson,break,note,session,metadata,finalize" help:"event kind to append"`
	Session         string `flag:"session" help:"session name (e.g. Morning, Afternoon)"`
	Leader          string `flag:"leader" help:"leader name (lesson/break)"`
	CoLeaders       string `flag:"co-leaders" help:"comma-separated co-leader names"`
	Book            string `flag:"book" help:"tune book override"`
	Page            string `flag:"page" help:"page number (e.g. 47b)"`
	Title           string `flag:"title" help:"song title, break label, or updated singing title"`
	Key             string `flag:"key" help:"musical key"`
	InMemory        string `flag:"in-memory" help:"honoree for memorial lesson"`
	BreakKind       string `flag:"break-kind" default:"recess" enum:"recess,dinner,memorial,business,opening_prayer,closing_prayer,other" help:"break kind when --kind=break"`
	Category        string `flag:"category" help:"note category when --kind=note"`
	Notes           string `flag:"notes" help:"free-form notes or note text"`
	Date            string `flag:"date" help:"session date when --kind=session"`
	Officers        string `flag:"officers" help:"officers as Role=Name pairs separated by commas (for --kind=metadata)"`
	Committee       string `flag:"committee" help:"comma-separated arranging committee members (for --kind=metadata)"`
	Resolutions     string `flag:"resolutions" help:"semicolon-separated resolutions (for --kind=metadata)"`
	Deceased        string `flag:"deceased" help:"comma-separated memorial deceased names (for --kind=metadata)"`
	SickShutIn      string `flag:"sick-shut-in" help:"comma-separated sick and shut-in names (for --kind=metadata)"`
	Attendance      string `flag:"attendance" help:"total attendance count (for --kind=metadata)"`
	NextYear        string `flag:"next-year" help:"next singing date text (for --kind=metadata)"`
	ExpectedVersion int64  `flag:"expected-version" default:"-1" help:"expected stream version for OCC (-1 uses current version)"`
	Lookup          bool   `flag:"lookup" help:"resolve song title/key and canonical leader name from minutes.db (read-only)"`
	Actor           string `flag:"actor" help:"actor/secretary name"`
	JSON            bool   `flag:"json" help:"print appended event as JSON"`
}

func (c *SecretaryLogCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	sg, err := st.GetSinging(ctx, c.Singing)
	if err != nil {
		return err
	}
	expectedVer, err := resolveExpectedVersion(ctx, st, c.Singing, c.ExpectedVersion)
	if err != nil {
		return err
	}

	var in secretary.EventInput
	switch c.Kind {
	case "lesson":
		book := cmp.Or(c.Book, sg.DefaultBook, conf.Secretary.DefaultBook)
		leader := c.Leader
		title := c.Title
		key := c.Key
		if c.Lookup {
			lkp := optionalLookup(ctx, conf)
			if leader != "" {
				if lm, ok, lerr := lkp.ResolveLeader(ctx, leader); lerr == nil && ok {
					leader = lm.CanonicalName
				}
			}
			if c.Page != "" && (title == "" || key == "") {
				if sm, ok, serr := lkp.ResolveSong(ctx, book, c.Page); serr == nil && ok {
					title = cmp.Or(title, sm.Title)
					key = cmp.Or(key, sm.Keys)
				}
			}
		}
		in, err = secretary.NewEventInput(secretary.EventLessonRecorded, secretary.LessonPayload{
			Session:   c.Session,
			Leader:    leader,
			CoLeaders: splitCSVList(c.CoLeaders),
			Book:      book,
			Page:      c.Page,
			SongTitle: title,
			Key:       key,
			Notes:     c.Notes,
			InMemory:  c.InMemory,
		}, c.Actor)

	case "break":
		in, err = secretary.NewEventInput(secretary.EventBreakRecorded, secretary.BreakPayload{
			Session: c.Session,
			Kind:    secretary.BreakKind(c.BreakKind),
			Label:   c.Title,
			Leader:  c.Leader,
			Notes:   c.Notes,
		}, c.Actor)

	case "note":
		in, err = secretary.NewEventInput(secretary.EventNoteAdded, secretary.NotePayload{
			Session:  c.Session,
			Category: c.Category,
			Text:     cmp.Or(c.Notes, c.Title),
		}, c.Actor)

	case "session":
		in, err = secretary.NewEventInput(secretary.EventSessionStarted, secretary.SessionStartedPayload{
			Name: cmp.Or(c.Session, c.Title),
			Date: c.Date,
		}, c.Actor)

	case "metadata":
		var mp secretary.MetadataPayload
		mp.Title = c.Title
		mp.Officers = parseKeyValues(c.Officers)
		if c.Committee != "" {
			mp.ArrangingComm = splitCSVList(c.Committee)
		}
		if c.Resolutions != "" {
			mp.Resolutions = splitSemiList(c.Resolutions)
		}
		if c.Deceased != "" {
			mp.MemorialDeceased = splitCSVList(c.Deceased)
		}
		if c.SickShutIn != "" {
			mp.MemorialSickShut = splitCSVList(c.SickShutIn)
		}
		if c.Attendance != "" {
			n, aerr := strconv.Atoi(c.Attendance)
			if aerr != nil {
				return fmt.Errorf("invalid --attendance %q: %w", c.Attendance, aerr)
			}
			mp.TotalAttendance = &n
		}
		mp.NextYearDate = c.NextYear
		in, err = secretary.NewEventInput(secretary.EventMetadataSet, mp, c.Actor)

	case "finalize":
		in, err = secretary.NewEventInput(secretary.EventSingingFinalized, secretary.FinalizedPayload{
			Summary: cmp.Or(c.Notes, c.Title),
		}, c.Actor)

	default:
		return fmt.Errorf("unknown --kind %q", c.Kind)
	}
	if err != nil {
		return err
	}

	appended, err := st.AppendEvents(ctx, c.Singing, expectedVer, []secretary.EventInput{in})
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(os.Stdout, appended[0])
	}
	if _, err := fmt.Fprintf(os.Stdout, "seq=%d type=%s\n", appended[0].SequenceNumber, appended[0].Type); err != nil {
		return err
	}
	return nil
}

type SecretaryRedlineCmd struct {
	DB              string `flag:"db" help:"override secretary SQLite database path"`
	Singing         string `flag:"singing" required:"true" help:"singing ID"`
	Seq             int64  `flag:"seq" required:"true" help:"target event sequence number to amend"`
	Tombstone       bool   `flag:"tombstone" help:"remove/cancel the target entry instead of replacing it"`
	Reason          string `flag:"reason" help:"reason for redline"`
	Session         string `flag:"session" help:"replacement session"`
	Leader          string `flag:"leader" help:"replacement leader"`
	CoLeaders       string `flag:"co-leaders" help:"replacement comma-separated co-leaders"`
	Book            string `flag:"book" help:"replacement book"`
	Page            string `flag:"page" help:"replacement page"`
	Title           string `flag:"title" help:"replacement song title or break label"`
	BreakKind       string `flag:"break-kind" help:"replacement break kind"`
	Category        string `flag:"category" help:"replacement note category"`
	Notes           string `flag:"notes" help:"replacement notes/text"`
	ExpectedVersion int64  `flag:"expected-version" default:"-1" help:"expected stream version for OCC (-1 uses current version)"`
	Actor           string `flag:"actor" help:"actor/secretary name"`
	JSON            bool   `flag:"json" help:"print redline event as JSON"`
}

func (c *SecretaryRedlineCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	events, err := st.ListEvents(ctx, c.Singing)
	if err != nil {
		return err
	}
	var target *secretary.Event
	for i := range events {
		if events[i].SequenceNumber == c.Seq {
			target = &events[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("%w: sequence %d not found in singing %s", secretary.ErrInvalidRedline, c.Seq, c.Singing)
	}

	expectedVer, err := resolveExpectedVersion(ctx, st, c.Singing, c.ExpectedVersion)
	if err != nil {
		return err
	}

	var replacement any
	if !c.Tombstone {
		switch target.Type {
		case secretary.EventLessonRecorded:
			var cur secretary.LessonPayload
			if err := json.Unmarshal(target.Payload, &cur); err != nil {
				return err
			}
			cur.Session = cmp.Or(c.Session, cur.Session)
			cur.Leader = cmp.Or(c.Leader, cur.Leader)
			if c.CoLeaders != "" {
				cur.CoLeaders = splitCSVList(c.CoLeaders)
			}
			cur.Book = cmp.Or(c.Book, cur.Book)
			cur.Page = cmp.Or(c.Page, cur.Page)
			cur.SongTitle = cmp.Or(c.Title, cur.SongTitle)
			cur.Notes = cmp.Or(c.Notes, cur.Notes)
			replacement = cur

		case secretary.EventBreakRecorded:
			var cur secretary.BreakPayload
			if err := json.Unmarshal(target.Payload, &cur); err != nil {
				return err
			}
			cur.Session = cmp.Or(c.Session, cur.Session)
			if c.BreakKind != "" {
				cur.Kind = secretary.BreakKind(c.BreakKind)
			}
			cur.Label = cmp.Or(c.Title, cur.Label)
			cur.Leader = cmp.Or(c.Leader, cur.Leader)
			cur.Notes = cmp.Or(c.Notes, cur.Notes)
			replacement = cur

		case secretary.EventNoteAdded:
			var cur secretary.NotePayload
			if err := json.Unmarshal(target.Payload, &cur); err != nil {
				return err
			}
			cur.Session = cmp.Or(c.Session, cur.Session)
			cur.Category = cmp.Or(c.Category, cur.Category)
			cur.Text = cmp.Or(c.Notes, c.Title, cur.Text)
			replacement = cur

		default:
			return fmt.Errorf("%w: redline replacement via CLI not supported for %s", secretary.ErrInvalidRedline, target.Type)
		}
	}

	in, err := secretary.NewRedlineInput(c.Seq, target.Type, c.Tombstone, c.Reason, replacement, c.Actor)
	if err != nil {
		return err
	}
	appended, err := st.AppendEvents(ctx, c.Singing, expectedVer, []secretary.EventInput{in})
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(os.Stdout, appended[0])
	}
	if _, err := fmt.Fprintf(os.Stdout, "seq=%d amends=%d tombstone=%v\n", appended[0].SequenceNumber, c.Seq, c.Tombstone); err != nil {
		return err
	}
	return nil
}

type SecretaryShowCmd struct {
	DB      string `flag:"db" help:"override secretary SQLite database path"`
	Singing string `flag:"singing" required:"true" help:"singing ID"`
	Audit   bool   `flag:"audit" help:"show full chronological event and redline audit trail"`
	JSON    bool   `flag:"json" help:"print projection or audit trail as JSON"`
}

func (c *SecretaryShowCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	events, err := st.ListEvents(ctx, c.Singing)
	if err != nil {
		return err
	}

	if c.Audit {
		trail, err := secretary.BuildAuditTrail(events)
		if err != nil {
			return err
		}
		if c.JSON {
			return writeJSON(os.Stdout, trail)
		}
		for _, ae := range trail {
			if _, err := fmt.Fprintf(os.Stdout, "#%d\t%s\t%s\n", ae.SequenceNumber, ae.Action, ae.Summary); err != nil {
				return err
			}
		}
		return nil
	}

	proj, err := secretary.Fold(events)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(os.Stdout, proj)
	}
	if _, err := fmt.Fprintf(os.Stdout, "%s (%s) - %s [version=%d entries=%d redlines=%d tombstones=%d]\n",
		proj.Singing.Title, proj.Singing.Classification, proj.Singing.StartDate,
		proj.Version, len(proj.Entries), proj.RedlineCount, proj.TombstoneCount); err != nil {
		return err
	}
	for _, e := range proj.Entries {
		mark := ""
		if e.Redlined {
			mark = fmt.Sprintf(" [redlined by #%d]", e.RedlinedBySeq)
		}
		switch e.Type {
		case secretary.EventLessonRecorded:
			if e.Lesson != nil {
				if _, err := fmt.Fprintf(os.Stdout, "  #%d [%s] %s, %s%s\n", e.SequenceNumber, e.Session, e.Lesson.Leader, e.Lesson.Page, mark); err != nil {
					return err
				}
			}
		case secretary.EventBreakRecorded:
			if e.Break != nil {
				if _, err := fmt.Fprintf(os.Stdout, "  #%d [%s] BREAK %s%s\n", e.SequenceNumber, e.Session, cmp.Or(e.Break.Label, string(e.Break.Kind)), mark); err != nil {
					return err
				}
			}
		case secretary.EventNoteAdded:
			if e.Note != nil {
				if _, err := fmt.Fprintf(os.Stdout, "  #%d [%s] NOTE %s%s\n", e.SequenceNumber, e.Session, e.Note.Text, mark); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

type SecretaryExportCmd struct {
	DB          string `flag:"db" help:"override secretary SQLite database path"`
	Singing     string `flag:"singing" required:"true" help:"singing ID"`
	Format      string `flag:"format" default:"csv" enum:"csv,sheets" help:"export destination format"`
	Out         string `flag:"out" help:"output CSV file path (default: stdout)"`
	SheetID     string `flag:"sheet-id" help:"Google Sheets spreadsheet ID (for --format=sheets)"`
	Credentials string `flag:"credentials" help:"Google service account JSON path (defaults to config secretary.google_credentials_file)"`
}

func (c *SecretaryExportCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	events, err := st.ListEvents(ctx, c.Singing)
	if err != nil {
		return err
	}
	proj, err := secretary.Fold(events)
	if err != nil {
		return err
	}

	switch c.Format {
	case "csv":
		w, cleanup, err := openOutput(c.Out)
		if err != nil {
			return err
		}
		defer cleanup()
		return secretary.ExportCSV(w, proj)

	case "sheets":
		creds := home.TryExpandDirectory(cmp.Or(c.Credentials, conf.Secretary.GoogleCredentialsFile))
		client, err := secretary.NewGoogleSheetClient(ctx, creds)
		if err != nil {
			return err
		}
		return secretary.ExportToSheet(ctx, client, c.SheetID, proj)

	default:
		return fmt.Errorf("unknown --format %q", c.Format)
	}
}

type SecretaryImportCmd struct {
	DB              string `flag:"db" help:"override secretary SQLite database path"`
	Singing         string `flag:"singing" required:"true" help:"singing ID"`
	Format          string `flag:"format" default:"csv" enum:"csv,sheets" help:"import source format"`
	In              string `flag:"in" help:"input CSV file path (default: stdin)"`
	SheetID         string `flag:"sheet-id" help:"Google Sheets spreadsheet ID (for --format=sheets)"`
	Credentials     string `flag:"credentials" help:"Google service account JSON path (defaults to config secretary.google_credentials_file)"`
	ExpectedVersion int64  `flag:"expected-version" default:"-1" help:"expected stream version for OCC (-1 uses current version)"`
	Actor           string `flag:"actor" help:"actor/secretary name"`
}

func (c *SecretaryImportCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	expectedVer, err := resolveExpectedVersion(ctx, st, c.Singing, c.ExpectedVersion)
	if err != nil {
		return err
	}

	var imported []secretary.Event
	switch c.Format {
	case "csv":
		r, cleanup, err := openInput(c.In)
		if err != nil {
			return err
		}
		defer cleanup()
		imported, err = secretary.ImportCSV(ctx, st, c.Singing, expectedVer, c.Actor, r)
		if err != nil {
			return err
		}

	case "sheets":
		creds := home.TryExpandDirectory(cmp.Or(c.Credentials, conf.Secretary.GoogleCredentialsFile))
		client, err := secretary.NewGoogleSheetClient(ctx, creds)
		if err != nil {
			return err
		}
		imported, err = secretary.ImportFromSheet(ctx, client, st, c.Singing, expectedVer, c.Actor, c.SheetID)
		if err != nil {
			return err
		}

	default:
		return fmt.Errorf("unknown --format %q", c.Format)
	}

	if _, err := fmt.Fprintf(os.Stdout, "imported=%d\n", len(imported)); err != nil {
		return err
	}
	return nil
}

type SecretaryFormatCmd struct {
	DB      string `flag:"db" help:"override secretary SQLite database path"`
	Singing string `flag:"singing" required:"true" help:"singing ID"`
	Format  string `flag:"format" default:"text" enum:"text,json" help:"output format (canonical minutes text or submission JSON bundle)"`
	Out     string `flag:"out" help:"output file path (default: stdout)"`
}

func (c *SecretaryFormatCmd) Run(ctx context.Context) error {
	app, err := openSecretaryStore(ctx, c.DB)
	if err != nil {
		return err
	}
	ctx = app.Context
	conf, st := app.Config, app.Store
	_ = conf
	defer func() { _ = st.Close() }()

	events, err := st.ListEvents(ctx, c.Singing)
	if err != nil {
		return err
	}
	proj, err := secretary.Fold(events)
	if err != nil {
		return err
	}

	w, cleanup, err := openOutput(c.Out)
	if err != nil {
		return err
	}
	defer cleanup()

	switch c.Format {
	case "text":
		text, err := secretary.FormatMinutesText(proj)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, text)
		return err

	case "json":
		bundle, err := secretary.BuildSubmissionBundle(proj, events)
		if err != nil {
			return err
		}
		data, err := secretary.FormatSubmissionJSON(bundle)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err

	default:
		return fmt.Errorf("unknown --format %q", c.Format)
	}
}

type application struct {
	context.Context
	Config *odem.Configuration
	Store  *secretary.Store
}

func openSecretaryStore(ctx context.Context, overridePath string) (*application, error) {
	ctx, conf, err := odemcli.Config(ctx)
	if err != nil {
		return nil, err
	}
	st, err := secretary.Open(ctx, home.TryExpandDirectory(cmp.Or(overridePath, conf.Secretary.DBPath)))
	if err != nil {
		return nil, err
	}
	return &application{Context: ctx, Config: conf, Store: st}, nil
}

func optionalLookup(ctx context.Context, conf *odem.Configuration) *secretary.Lookup {
	if _, err := os.Stat(db.Path()); err != nil {
		return secretary.NewLookup(nil)
	}
	roConf := *conf
	roConf.Settings.ManualReloadDB = true
	conn, err := db.Connect(odem.WithConfiguration(ctx, &roConf))
	if err != nil {
		return secretary.NewLookup(nil)
	}
	return secretary.NewLookup(conn)
}

func resolveExpectedVersion(ctx context.Context, st *secretary.Store, singingID string, flagVal int64) (int64, error) {
	if flagVal >= 0 {
		return flagVal, nil
	}
	return st.CurrentVersion(ctx, singingID)
}

func openOutput(path string) (io.Writer, func(), error) {
	if path == "" || path == "-" {
		return os.Stdout, func() {}, nil
	}
	path = home.TryExpandDirectory(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, func() {}, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, func() {}, err
	}
	return f, func() { _ = f.Close() }, nil
}

func openInput(path string) (io.Reader, func(), error) {
	if path == "" || path == "-" {
		return os.Stdin, func() {}, nil
	}
	f, err := os.Open(home.TryExpandDirectory(path))
	if err != nil {
		return nil, func() {}, err
	}
	return f, func() { _ = f.Close() }, nil
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func splitCSVList(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func splitSemiList(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ";") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func parseKeyValues(raw string) map[string]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := make(map[string]string)
	for _, pair := range strings.Split(raw, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
