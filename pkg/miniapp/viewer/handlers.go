package viewer

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/miniapp"
	"github.com/tychoish/odem/pkg/models"
)

const (
	defaultResultLimit   = 25
	maxResultLimit       = 100
	maxMessengerMessages = 6
	maxSuggestions       = 20
)

type cache struct {
	conn *db.Connection

	leadersOnce sync.Once
	leaders     []string
	leadersErr  error

	songsOnce sync.Once
	songs     []Suggestion
	songsErr  error

	singingsOnce sync.Once
	singings     []Suggestion
	singingsErr  error

	keysOnce sync.Once
	keys     []string
	keysErr  error
}

func newCache(conn *db.Connection) *cache {
	return &cache{conn: conn}
}

func (c *cache) searchLeaders(ctx context.Context, q string) ([]Suggestion, error) {
	if c.conn == nil {
		return nil, nil
	}
	c.leadersOnce.Do(func() {
		var seen = map[string]struct{}{}
		for name, err := range c.conn.AllLeaderNames(ctx) {
			if err != nil {
				c.leadersErr = err
				return
			}
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			c.leaders = append(c.leaders, name)
		}
		slices.Sort(c.leaders)
	})
	if c.leadersErr != nil {
		return nil, c.leadersErr
	}
	ql := strings.ToLower(strings.TrimSpace(q))
	var out []Suggestion
	for _, name := range c.leaders {
		if ql == "" || strings.Contains(strings.ToLower(name), ql) {
			out = append(out, Suggestion{Value: name, Label: name})
			if len(out) >= maxSuggestions {
				break
			}
		}
	}
	return out, nil
}

func (c *cache) searchSongs(ctx context.Context, q string) ([]Suggestion, error) {
	if c.conn == nil {
		return nil, nil
	}
	c.songsOnce.Do(func() {
		for s, err := range c.conn.AllSongDetails(ctx) {
			if err != nil {
				c.songsErr = err
				return
			}
			label := fmt.Sprintf("%s — %s", s.PageNum, s.SongTitle)
			c.songs = append(c.songs, Suggestion{Value: s.PageNum, Label: label})
		}
	})
	if c.songsErr != nil {
		return nil, c.songsErr
	}
	ql := strings.ToLower(strings.TrimSpace(q))
	var out []Suggestion
	for _, item := range c.songs {
		if ql == "" || strings.Contains(strings.ToLower(item.Label), ql) {
			out = append(out, item)
			if len(out) >= maxSuggestions {
				break
			}
		}
	}
	return out, nil
}

func (c *cache) searchSingings(ctx context.Context, q string) ([]Suggestion, error) {
	if c.conn == nil {
		return nil, nil
	}
	c.singingsOnce.Do(func() {
		seen := map[string]struct{}{}
		for info, err := range c.conn.AllSingings(ctx) {
			if err != nil {
				c.singingsErr = err
				return
			}
			name := strings.ReplaceAll(info.SingingName, "\\n", "; ")
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			label := name
			if info.SingingLocation != "" {
				label = fmt.Sprintf("%s (%s)", label, info.SingingLocation)
			}
			c.singings = append(c.singings, Suggestion{Value: name, Label: label})
		}
		slices.SortFunc(c.singings, func(a, b Suggestion) int {
			return strings.Compare(a.Value, b.Value)
		})
	})
	if c.singingsErr != nil {
		return nil, c.singingsErr
	}
	ql := strings.ToLower(strings.TrimSpace(q))
	var out []Suggestion
	for _, item := range c.singings {
		if ql == "" || strings.Contains(strings.ToLower(item.Label), ql) {
			out = append(out, item)
			if len(out) >= maxSuggestions {
				break
			}
		}
	}
	return out, nil
}

func (c *cache) allKeys(ctx context.Context) []string {
	if c.conn == nil {
		return nil
	}
	c.keysOnce.Do(func() {
		for k, err := range c.conn.AllKeys(ctx) {
			if err != nil {
				c.keysErr = err
				return
			}
			if k != "" {
				c.keys = append(c.keys, k)
			}
		}
		slices.Sort(c.keys)
	})
	return c.keys
}

type handlers struct {
	markdownReplacer *strings.Replacer
	conn             *db.Connection
	cache            *cache
	renderer         miniapp.Renderer
}

func (h *handlers) handleHome(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	ops, total := listMessengerOps(q)
	vm := HomeView{
		Title:    "Minutes Operations",
		Query:    q,
		TotalOps: total,
		Ops:      ops,
	}
	if miniapp.IsHTMX(r) {
		if err := h.renderer.RenderPartial(w, "op_list", vm); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.renderer.RenderPage(w, r, "home.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *handlers) handleOp(w http.ResponseWriter, r *http.Request) {
	opName := r.PathValue("name")
	op := dispatch.NewMinutesAppOperation(opName)
	if !op.Ok() {
		http.NotFound(w, r)
		return
	}
	reg := op.Registry()
	if !reg.HasMessenger() && !reg.IsDocumentOp() {
		http.NotFound(w, r)
		return
	}

	vm := h.buildOpView(r, op)
	if r.URL.Query().Get("run") == "1" {
		res := h.executeOp(r.Context(), op, paramsFromRequest(r, vm.Op))
		vm.Result = &res
	}
	if err := h.renderer.RenderPage(w, r, "op.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *handlers) handleRunOp(w http.ResponseWriter, r *http.Request) {
	opName := r.PathValue("name")
	op := dispatch.NewMinutesAppOperation(opName)
	if !op.Ok() {
		http.NotFound(w, r)
		return
	}
	reg := op.Registry()
	if !reg.HasMessenger() && !reg.IsDocumentOp() {
		http.NotFound(w, r)
		return
	}

	vm := h.buildOpView(r, op)
	res := h.executeOp(r.Context(), op, paramsFromRequest(r, vm.Op))
	vm.Result = &res

	if miniapp.IsHTMX(r) {
		if err := h.renderer.RenderPartial(w, "results", res); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.renderer.RenderPage(w, r, "op.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *handlers) handleSearchLeaders(w http.ResponseWriter, r *http.Request) {
	q := cmp.Or(r.URL.Query().Get("q"), r.URL.Query().Get("name"))
	items, err := h.cache.searchLeaders(r.Context(), q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	vm := SuggestionsView{
		Kind:          "leaders",
		TargetInputID: cmp.Or(r.URL.Query().Get("target"), "input-name"),
		Query:         q,
		Items:         items,
	}
	if err := h.renderer.RenderPartial(w, "suggestions", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *handlers) handleSearchSongs(w http.ResponseWriter, r *http.Request) {
	q := cmp.Or(r.URL.Query().Get("q"), r.URL.Query().Get("song"), r.URL.Query().Get("name"))
	items, err := h.cache.searchSongs(r.Context(), q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	vm := SuggestionsView{
		Kind:          "songs",
		TargetInputID: cmp.Or(r.URL.Query().Get("target"), "input-song"),
		Query:         q,
		Items:         items,
	}
	if err := h.renderer.RenderPartial(w, "suggestions", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *handlers) handleSearchSingings(w http.ResponseWriter, r *http.Request) {
	q := cmp.Or(r.URL.Query().Get("q"), r.URL.Query().Get("name"))
	items, err := h.cache.searchSingings(r.Context(), q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	vm := SuggestionsView{
		Kind:          "singings",
		TargetInputID: cmp.Or(r.URL.Query().Get("target"), "input-name"),
		Query:         q,
		Items:         items,
	}
	if err := h.renderer.RenderPartial(w, "suggestions", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *handlers) buildOpView(r *http.Request, op dispatch.MinutesOperation) OpView {
	s := summarizeOp(op)
	limit := parseLimit(r.URL.Query().Get("limit"))
	vm := OpView{
		Op:    s,
		Name:  r.URL.Query().Get("name"),
		Song:  r.URL.Query().Get("song"),
		Years: r.URL.Query().Get("years"),
		Limit: limit,
	}
	if s.NeedsKey {
		vm.Keys = h.cache.allKeys(r.Context())
	}
	if s.NeedsLocal {
		locs := models.AllLocalities()
		vm.Localities = make([]string, len(locs))
		for i, l := range locs {
			vm.Localities[i] = string(l)
		}
	}
	return vm
}

func (h *handlers) executeOp(ctx context.Context, op dispatch.MinutesOperation, p models.Params) ResultView {
	reg := op.Registry()
	if h.conn == nil {
		return ResultView{Command: reg.Command, Title: reg.Command, Error: "database connection unavailable"}
	}

	if reg.IsDocumentOp() && !reg.HasMessenger() {
		var buf bytes.Buffer
		if err := reg.CallReporterToWriter(ctx, h.conn, p, &buf); err != nil {
			return ResultView{Command: reg.Command, Title: reg.Command, Error: err.Error()}
		}
		return ResultView{
			Command:     reg.Command,
			Title:       reg.Command,
			RawMarkdown: strings.TrimSpace(buf.String()),
			Count:       1,
		}
	}

	var parts []string
	truncated := false
	for msg, err := range reg.GetMessenger()(ctx, h.conn, p) {
		if err != nil {
			if len(parts) == 0 {
				return ResultView{Command: reg.Command, Title: reg.Command, Error: err.Error()}
			}
			truncated = true
			break
		}
		if msg == nil {
			continue
		}
		parts = append(parts, msg.String())
		if len(parts) >= maxMessengerMessages {
			truncated = true
			break
		}
	}
	rv := h.parseResultView(reg.Command, strings.Join(parts, "\n\n"))
	rv.Truncated = truncated
	return rv
}

func paramsFromRequest(r *http.Request, op OpSummary) models.Params {
	q := r.URL.Query()
	p := models.Params{
		Name:  strings.TrimSpace(q.Get("name")),
		Song:  strings.TrimSpace(q.Get("song")),
		Limit: parseLimit(q.Get("limit")),
		Years: parseYears(q.Get("years")),
	}
	if op.NeedsSong && p.Song == "" && p.Name != "" {
		p.Song = p.Name
	}
	return p
}

func parseLimit(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return defaultResultLimit
	}
	if n > maxResultLimit {
		return maxResultLimit
	}
	return n
}

func parseYears(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var years []int
	for _, tok := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';'
	}) {
		if y, err := strconv.Atoi(tok); err == nil {
			years = append(years, y)
		}
	}
	return years
}
