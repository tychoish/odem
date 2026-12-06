package ep

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/fnx"
	"github.com/tychoish/fun/wpa"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/mcpsrv"
	"github.com/tychoish/odem/pkg/navigator"
	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/reportui"
	"github.com/tychoish/odem/pkg/tgbot"
)

type MCPCmd struct {
	odemcli.ConfigFlags
	HTTP bool   `flag:"http" help:"call to start use the http service"`
	Addr string `flag:"addr" help:"address/interface to listen for requests (default: 127.0.0.1)"`
	Port int    `flag:"port" help:"set the port to run the http service on (default: 1844)"`

	parentCfg *odemcli.ConfigFlags
}

func (m *MCPCmd) Run(ctx context.Context) error {
	return odemcli.RunWithDB(ctx, []odemcli.ConfigFlags{m.ConfigFlags, derefCfg(m.parentCfg)}, func(conf *odem.Configuration) {
		conf.Runtime.RemoteMCP = m.HTTP
		conf.Services.Address = cmp.Or(m.Addr, conf.Services.Address, "127.0.0.1")
		conf.Services.Port = cmp.Or(m.Port, conf.Services.Port, 1844)
	}, func(ctx context.Context, conn *db.Connection) error {
		return mcpsrv.New(odem.GetConfiguration(ctx), conn, dispatch.AllMinutesAppMCPHandlers()).Run(ctx)
	})
}

type WebhookFlags struct {
	Enabled bool   `flag:"enabled" help:"enable webhook mode (default: long polling)"`
	URL     string `flag:"url" help:"public URL Telegram will call, e.g. https://bot.example.com:443/path (overrides config)"`
	Listen  string `flag:"listen" help:"local address to listen on for webhook updates, e.g. :8080 (default: port from webhook URL)"`
}

type TelegramFlags struct {
	MaxSelectionAttempts int `flag:"max-selection-attempts" help:"number of failed lookup attempts before aborting a selection (default: 3)"`
}

type TelegramCmd struct {
	odemcli.ConfigFlags
	Webhook  WebhookFlags  `flag:"webhook"`
	Telegram TelegramFlags `flag:"telegram"`

	parentCfg *odemcli.ConfigFlags
}

func (t *TelegramCmd) Run(ctx context.Context) error {
	return odemcli.RunWithDB(ctx, []odemcli.ConfigFlags{t.ConfigFlags, derefCfg(t.parentCfg)}, func(conf *odem.Configuration) {
		conf.Telegram.Webhook.Enabled = cmp.Or(t.Webhook.Enabled, conf.Telegram.Webhook.Enabled)
		conf.Telegram.Webhook.URL = cmp.Or(t.Webhook.URL, conf.Telegram.Webhook.URL)
		conf.Telegram.Webhook.Listen = cmp.Or(t.Webhook.Listen, conf.Telegram.Webhook.Listen)
		conf.Telegram.MaxSelectionAttempts = cmp.Or(t.Telegram.MaxSelectionAttempts, conf.Telegram.MaxSelectionAttempts)
	}, func(ctx context.Context, conn *db.Connection) error {
		return tgbot.NewService(ctx, odem.GetConfiguration(ctx), conn).Start(ctx)
	})
}

type NavigateCmd struct {
	odemcli.ConfigFlags
	parentCfg *odemcli.ConfigFlags
}

func (n *NavigateCmd) Run(ctx context.Context) error {
	return odemcli.RunWithDB(ctx, []odemcli.ConfigFlags{n.ConfigFlags, derefCfg(n.parentCfg)}, nil, func(ctx context.Context, conn *db.Connection) error {
		return navigator.New(conn).Run(ctx)
	})
}

type FuzzyCmd struct {
	odemcli.ConfigFlags
	dispatch.ReportFlags

	MostLed             dispatch.ReportOpCmd `cmd:"most-led" help:"return all of the lessons a leader has given, and their frequence with information about the song (page, title, key)."`
	Dossier             dispatch.ReportOpCmd `cmd:"dossier" help:"a complete report on a leader; with longer runtime"`
	LeadHistory         dispatch.ReportOpCmd `cmd:"lead-history" help:"all leads for a leader, with details about the song and the singing"`
	LeaderSingings      dispatch.ReportOpCmd `cmd:"leader-singings" help:"singings a leader attended, with their lead count, total leaders, and locality"`
	Songs               dispatch.ReportOpCmd `cmd:"songs" help:"return basic information about a song, with the leaders who have led the song the most."`
	Singings            dispatch.ReportOpCmd `cmd:"singings" help:"provide basic information about a specific singing, with the leaders and the songs they led."`
	Buddies             dispatch.ReportOpCmd `cmd:"buddies" help:"return the singers most-frequent co-attenders of of singings for one singer."`
	Strangers           dispatch.ReportOpCmd `cmd:"strangers" help:"return singers that the specified singer has never sung with, (but most of their buddies have!)"`
	ActiveStrangers     dispatch.ReportOpCmd `cmd:"active-strangers" help:"return active singers (led within the last 4 years) that the specified singer has never sung with, but most of their buddies have."`
	PopularAsObserved   dispatch.ReportOpCmd `cmd:"popular-as-observed" help:"songs ordered by number of leads of all songs sung at singings thatone singer has attended."`
	PopularLocally      dispatch.ReportOpCmd `cmd:"popular-locally" help:"songs ordered by number of leads at all singings in a particular region."`
	Popular             dispatch.ReportOpCmd `cmd:"popular" help:"songs ordered by the number of leads at all singings in a particular year or years. Negative values remove that year's singings."`
	NeverSung           dispatch.ReportOpCmd `cmd:"never-sung" help:"the songs that the specified singer has never *sung* at a minuted singing."`
	NeverLed            dispatch.ReportOpCmd `cmd:"never-led" help:"songs that the specified singer has never *led* at a minuted singing."`
	UnfamilarHits       dispatch.ReportOpCmd `cmd:"unfamilar-hits" help:"the most popular songs that a singer has sung less often"`
	Connectedness       dispatch.ReportOpCmd `cmd:"connectedness" help:"singers, ordered by their connectedness ratio, or the percentge of the community they've sung with."`
	ConnectednessActive dispatch.ReportOpCmd `cmd:"connectedness-active" help:"active singers (led in last 4 years), ordered by their connectedness ratio among other active singers."`
	LeaderRoleModels    dispatch.ReportOpCmd `cmd:"leader-role-models" help:"a leaders most frequently led songs, with that song's most frequently leader."`
	ActiveRoleModels    dispatch.ReportOpCmd `cmd:"active-role-models" help:"a leader's most-led songs with the most-frequent *active* leader of each song."`
	TopLeaders          dispatch.ReportOpCmd `cmd:"top-leaders" help:"leaders ordered by total minuted leads; optionally filtered by song (page number) or year (default: all time)."`
	LeaderFavoriteKey   dispatch.ReportOpCmd `cmd:"leader-favorite-key" help:"musical keys ordered by the number of leads a given leader has given in each key"`
	Debuts              dispatch.ReportOpCmd `cmd:"debuts" help:"leaders making their debut in a given year, by lead count"`
	SongsByKey          dispatch.ReportOpCmd `cmd:"songs-by-key" help:"frequency of song keys in the minutes, with percentage of total"`
	LeaderShare         dispatch.ReportOpCmd `cmd:"leader-share" help:"all leaders ordered by their percentage of total leads optionally filtered by year"`
	Top20Leaders        dispatch.ReportOpCmd `cmd:"top20-leaders" help:"leaders ordered by number of songs for which they are the top-20 leads"`
	SingingsPerYear     dispatch.ReportOpCmd `cmd:"singings-per-year" help:"number of singings a leader attended per year"`
	LeaderByKey         dispatch.ReportOpCmd `cmd:"leader-by-key" help:"leaders ordered by number of leads in a given key"`
	SongsByWord         dispatch.ReportOpCmd `cmd:"songs-by-word" help:"search song lyrics for a word or phrase; returns page number, title, and the matching line."`
	Lyrics              dispatch.ReportOpCmd `cmd:"lyrics" help:"render the full text/lyrics of a song with its page number, title, music author, words author, meter, and key."`
	SongsInKey          dispatch.ReportOpCmd `cmd:"songs-in-key" help:"most frequently led songs in a given key"`
	Top20Active         dispatch.ReportOpCmd `cmd:"top20-active" help:"leaders ordered by number of top-20 songs who have led at least once in the last year"`
	Exit                dispatch.ReportOpCmd `cmd:"exit" help:"exit <181>"`
	SingingSelections   dispatch.ReportOpCmd `cmd:"singing-selections" help:"browse all singings; use to set singing context for subsequent operations"`
	SongSelections      dispatch.ReportOpCmd `cmd:"song-selections" help:"browse all songs in the Sacred Harp; use to set song context for subsequent operations"`
	LeaderSelection     dispatch.ReportOpCmd `cmd:"leader-selection" help:"browse all leaders at minuted singings; use to set leader context for subsequent operations"`
	YearSelections      dispatch.ReportOpCmd `cmd:"year-selections" help:"browse all years with minuted singings"`
	LocalitySelections  dispatch.ReportOpCmd `cmd:"locality-selections" help:"browse all localities (states, regional communities, etc.)"`

	parentCfg *odemcli.ConfigFlags
}

func (f *FuzzyCmd) Run(ctx context.Context) error {
	return odemcli.RunWithDB(ctx, []odemcli.ConfigFlags{f.ConfigFlags, derefCfg(f.parentCfg)}, nil, func(ctx context.Context, conn *db.Connection) error {
		if f.Name == "" {
			return dispatch.MinutesAppOpRetry.ReportDispatcher().Op(ctx, conn, nil)
		}
		return dispatch.MinutesAppOpRetry.ReportDispatcher().Op(ctx, conn, []string{f.Name})
	})
}

type ReportCmd struct {
	odemcli.ConfigFlags
	dispatch.ReportFlags

	MostLed             dispatch.ReportOpCmd `cmd:"most-led" help:"return all of the lessons a leader has given, and their frequence with information about the song (page, title, key)."`
	Dossier             dispatch.ReportOpCmd `cmd:"dossier" help:"a complete report on a leader; with longer runtime"`
	LeadHistory         dispatch.ReportOpCmd `cmd:"lead-history" help:"all leads for a leader, with details about the song and the singing"`
	LeaderSingings      dispatch.ReportOpCmd `cmd:"leader-singings" help:"singings a leader attended, with their lead count, total leaders, and locality"`
	Songs               dispatch.ReportOpCmd `cmd:"songs" help:"return basic information about a song, with the leaders who have led the song the most."`
	Singings            dispatch.ReportOpCmd `cmd:"singings" help:"provide basic information about a specific singing, with the leaders and the songs they led."`
	Buddies             dispatch.ReportOpCmd `cmd:"buddies" help:"return the singers most-frequent co-attenders of of singings for one singer."`
	Strangers           dispatch.ReportOpCmd `cmd:"strangers" help:"return singers that the specified singer has never sung with, (but most of their buddies have!)"`
	ActiveStrangers     dispatch.ReportOpCmd `cmd:"active-strangers" help:"return active singers (led within the last 4 years) that the specified singer has never sung with, but most of their buddies have."`
	PopularAsObserved   dispatch.ReportOpCmd `cmd:"popular-as-observed" help:"songs ordered by number of leads of all songs sung at singings thatone singer has attended."`
	PopularLocally      dispatch.ReportOpCmd `cmd:"popular-locally" help:"songs ordered by number of leads at all singings in a particular region."`
	Popular             dispatch.ReportOpCmd `cmd:"popular" help:"songs ordered by the number of leads at all singings in a particular year or years. Negative values remove that year's singings."`
	NeverSung           dispatch.ReportOpCmd `cmd:"never-sung" help:"the songs that the specified singer has never *sung* at a minuted singing."`
	NeverLed            dispatch.ReportOpCmd `cmd:"never-led" help:"songs that the specified singer has never *led* at a minuted singing."`
	UnfamilarHits       dispatch.ReportOpCmd `cmd:"unfamilar-hits" help:"the most popular songs that a singer has sung less often"`
	Connectedness       dispatch.ReportOpCmd `cmd:"connectedness" help:"singers, ordered by their connectedness ratio, or the percentge of the community they've sung with."`
	ConnectednessActive dispatch.ReportOpCmd `cmd:"connectedness-active" help:"active singers (led in last 4 years), ordered by their connectedness ratio among other active singers."`
	LeaderRoleModels    dispatch.ReportOpCmd `cmd:"leader-role-models" help:"a leaders most frequently led songs, with that song's most frequently leader."`
	ActiveRoleModels    dispatch.ReportOpCmd `cmd:"active-role-models" help:"a leader's most-led songs with the most-frequent *active* leader of each song."`
	TopLeaders          dispatch.ReportOpCmd `cmd:"top-leaders" help:"leaders ordered by total minuted leads; optionally filtered by song (page number) or year (default: all time)."`
	LeaderFavoriteKey   dispatch.ReportOpCmd `cmd:"leader-favorite-key" help:"musical keys ordered by the number of leads a given leader has given in each key"`
	Debuts              dispatch.ReportOpCmd `cmd:"debuts" help:"leaders making their debut in a given year, by lead count"`
	SongsByKey          dispatch.ReportOpCmd `cmd:"songs-by-key" help:"frequency of song keys in the minutes, with percentage of total"`
	LeaderShare         dispatch.ReportOpCmd `cmd:"leader-share" help:"all leaders ordered by their percentage of total leads optionally filtered by year"`
	Top20Leaders        dispatch.ReportOpCmd `cmd:"top20-leaders" help:"leaders ordered by number of songs for which they are the top-20 leads"`
	SingingsPerYear     dispatch.ReportOpCmd `cmd:"singings-per-year" help:"number of singings a leader attended per year"`
	LeaderByKey         dispatch.ReportOpCmd `cmd:"leader-by-key" help:"leaders ordered by number of leads in a given key"`
	SongsByWord         dispatch.ReportOpCmd `cmd:"songs-by-word" help:"search song lyrics for a word or phrase; returns page number, title, and the matching line."`
	Lyrics              dispatch.ReportOpCmd `cmd:"lyrics" help:"render the full text/lyrics of a song with its page number, title, music author, words author, meter, and key."`
	SongsInKey          dispatch.ReportOpCmd `cmd:"songs-in-key" help:"most frequently led songs in a given key"`
	Top20Active         dispatch.ReportOpCmd `cmd:"top20-active" help:"leaders ordered by number of top-20 songs who have led at least once in the last year"`
	Exit                dispatch.ReportOpCmd `cmd:"exit" help:"exit <181>"`
	SingingSelections   dispatch.ReportOpCmd `cmd:"singing-selections" help:"browse all singings; use to set singing context for subsequent operations"`
	SongSelections      dispatch.ReportOpCmd `cmd:"song-selections" help:"browse all songs in the Sacred Harp; use to set song context for subsequent operations"`
	LeaderSelection     dispatch.ReportOpCmd `cmd:"leader-selection" help:"browse all leaders at minuted singings; use to set leader context for subsequent operations"`
	YearSelections      dispatch.ReportOpCmd `cmd:"year-selections" help:"browse all years with minuted singings"`
	LocalitySelections  dispatch.ReportOpCmd `cmd:"locality-selections" help:"browse all localities (states, regional communities, etc.)"`
	Generate            ReportGenerateCmd    `cmd:"generate" help:"render a report for a specific user, with interactive user selection"`
	Batch               ReportBatchCmd       `cmd:"batch" help:"render all configured reports"`

	parentCfg *odemcli.ConfigFlags
}

func (r *ReportCmd) Run(ctx context.Context) error {
	return odemcli.RunWithDB(ctx, []odemcli.ConfigFlags{r.ConfigFlags, derefCfg(r.parentCfg)}, nil, func(ctx context.Context, conn *db.Connection) error {
		return dispatch.MinutesAppOpRetry.ReportDispatcher().Report(ctx, conn, r.ReportFlags.ToParams(nil, nil, false))
	})
}

type ReportGenerateCmd struct {
	odemcli.ConfigFlags
	dispatch.ReportFlags
	Args []string `narg:"rest"`

	parentCfgs []*odemcli.ConfigFlags
	parentRpt  *dispatch.ReportFlags
}

func (g *ReportGenerateCmd) Run(ctx context.Context) error {
	cfgs := make([]odemcli.ConfigFlags, 0, 1+len(g.parentCfgs))
	cfgs = append(cfgs, g.ConfigFlags)
	for _, p := range g.parentCfgs {
		if p != nil {
			cfgs = append(cfgs, *p)
		}
	}
	return odemcli.RunWithDB(ctx, cfgs, nil, func(ctx context.Context, conn *db.Connection) error {
		return reportui.Leader(ctx, conn, g.ReportFlags.ToParams(g.Args, g.parentRpt, false))
	})
}

type ReportBatchCmd struct {
	odemcli.ConfigFlags
	parentCfgs []*odemcli.ConfigFlags
}

func (b *ReportBatchCmd) Run(ctx context.Context) error {
	cfgs := make([]odemcli.ConfigFlags, 0, 1+len(b.parentCfgs))
	cfgs = append(cfgs, b.ConfigFlags)
	for _, p := range b.parentCfgs {
		if p != nil {
			cfgs = append(cfgs, *p)
		}
	}
	return odemcli.RunWithDB(ctx, cfgs, nil, func(ctx context.Context, conn *db.Connection) error {
		conf := odem.GetConfiguration(ctx)
		path := filepath.Join(erc.Must(os.Getwd()), conf.Reports.BasePath)

		var ec erc.Collector
		var jobs dt.List[fnx.Worker]

		// There's only one batch right now, and there's no benefit to splitting it up rn.
		for batch := range slices.Values(conf.Reports.Batches) {
			jobs.Extend(reportui.LeaderJobs(conn, filepath.Join(batch.Name, path), batch.Leaders))
		}

		ec.Push(wpa.RunWithPool(jobs.IteratorFront(), wpa.WorkerGroupConfDefaults()).Run(ctx))

		return ec.Resolve()
	})
}
