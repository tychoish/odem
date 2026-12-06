package tgbot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	etron "github.com/NicoNex/echotron/v3"
	"github.com/tychoish/fun/dt"
	"github.com/tychoish/fun/irt"
	"github.com/tychoish/fun/srv"
	"github.com/tychoish/fun/strut"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/db"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/reportui"
)

type recordedCall struct {
	method string
	text   string
	data   string
}

type mockTG struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []recordedCall
	next  atomic.Int64
}

func newMockTG(t *testing.T) *mockTG {
	t.Helper()
	m := &mockTG{}
	m.next.Store(100)
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		q := r.URL.Query()
		text := q.Get("text")
		if text == "" {
			if vals, err := url.ParseQuery(string(body)); err == nil {
				text = vals.Get("text")
			}
		}
		method := strings.TrimPrefix(r.URL.Path, "/bot_test/")
		m.mu.Lock()
		m.calls = append(m.calls, recordedCall{
			method: method,
			text:   text,
			data:   strut.JOIN.WithSpace().Strings(r.URL.RawQuery, string(body)),
		})
		m.mu.Unlock()

		id := m.next.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"result": map[string]any{
				"message_id": id,
				"id":         id,
			},
		})
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockTG) texts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, c := range m.calls {
		if c.method == "sendMessage" {
			out = append(out, c.text)
		}
	}
	return out
}

func (m *mockTG) hasMethod(method string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.calls {
		if c.method == method {
			return true
		}
	}
	return false
}

func (m *mockTG) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = nil
}

func testDBConn(t *testing.T) (*db.Connection, context.Context) {
	t.Helper()
	ctx, cancel := context.WithCancel(srv.WithCleanup(context.Background()))
	t.Cleanup(cancel)
	conf := &odem.Configuration{}
	ctx = odem.WithConfiguration(ctx, conf)
	conn, err := db.Connect(ctx)
	if err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	return conn, ctx
}

func newTestBotWithDB(t *testing.T, conn *db.Connection, ctx context.Context) (*metabot, *mockTG) {
	t.Helper()
	m := newMockTG(t)
	var off atomic.Bool
	conf := &odem.Configuration{}
	conf.Telegram.MaxSelectionAttempts = 3
	mb := &metabot{
		chatID:  12345,
		botID:   999,
		botName: "odem_test_bot",
		api:     etron.CustomAPI(strut.JOIN.WithConcat().Strings(m.srv.URL, "/bot_test/"), "_test"),
		db:      conn,
		ctx:     ctx,
		conf:    conf,
		off:     &off,
	}
	mb.bots.Store(0, mb.newBot(0))
	return mb, m
}

func msgUpdate(text string, threadID int) *etron.Update {
	return &etron.Update{
		Message: &etron.Message{
			ID:       1,
			ThreadID: threadID,
			From:     &etron.User{ID: 42, Username: "tester"},
			Chat:     etron.Chat{ID: 12345, Type: "private"},
			Text:     text,
		},
	}
}

func cbUpdate(data string, threadID int) *etron.Update {
	return &etron.Update{
		CallbackQuery: &etron.CallbackQuery{
			ID:   "cb1",
			From: &etron.User{ID: 42, Username: "tester"},
			Data: data,
			Message: &etron.Message{
				ID:       101,
				ThreadID: threadID,
				Chat:     etron.Chat{ID: 12345, Type: "private"},
			},
		},
	}
}

func TestBotSearchFlows(t *testing.T) {
	conn, ctx := testDBConn(t)

	t.Run("most-led_plain_text", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("most-led", 0))
		mb.Update(msgUpdate("Bud Oliver", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Most led songs for **Bud Oliver**") {
			t.Errorf("unexpected output:\n%s", joined)
		}
	})

	t.Run("most-led_slash_command_with_mention", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/most-led@odem_test_bot", 0))
		mb.Update(msgUpdate("@odem_test_bot Bud Oliver", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Most led songs for **Bud Oliver**") {
			t.Errorf("slash command /most-led failed, got:\n%s", joined)
		}
	})

	t.Run("menu_then_slash_command", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/menu", 0))
		tg.reset()
		mb.Update(msgUpdate("/most-led", 0))
		mb.Update(msgUpdate("Bud Oliver", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Most led songs for **Bud Oliver**") {
			t.Errorf("menu then /most-led failed, got:\n%s", joined)
		}
	})

	t.Run("menu_then_help_does_not_swallow", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/menu", 0))
		tg.reset()
		mb.Update(msgUpdate("/help", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "minutes app") {
			t.Errorf("expected help response after menu, got:\n%s", joined)
		}
	})

	t.Run("songs_with_trailing_space", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("songs", 0))
		mb.Update(msgUpdate("Corinth ", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Top leaders for song **32t**") {
			t.Errorf("song search with trailing space failed, got:\n%s", joined)
		}
	})

	t.Run("lyrics_by_page_and_title", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/lyrics", 0))
		mb.Update(msgUpdate("32t", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Corinth") {
			t.Errorf("lyrics search failed, got:\n%s", joined)
		}
	})

	t.Run("songs_by_word", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/songs-by-word", 0))
		mb.Update(msgUpdate("canaan", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Songs containing **canaan**") {
			t.Errorf("songs-by-word failed, got:\n%s", joined)
		}
	})

	t.Run("popular_locally_lowercase", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("popular-locally", 0))
		mb.Update(msgUpdate("ga", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Locally popular songs (**GA**)") {
			t.Errorf("popular-locally with lowercase 'ga' failed, got:\n%s", joined)
		}
	})

	t.Run("songs-in-key", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("songs-in-key", 0))
		mb.Update(msgUpdate("A Major", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Popular songs in key **A Major**") {
			t.Errorf("songs-in-key failed, got:\n%s", joined)
		}
	})

	t.Run("popular_year_zero_all_years", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("popular", 0))
		mb.Update(msgUpdate("0", 0))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Globally popular songs") || strings.Contains(joined, "error") {
			t.Errorf("popular with year '0' failed, got:\n%s", joined)
		}
	})

	t.Run("dossier_document_output", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/dossier", 0))
		b, ok := mb.bots.Load(0)
		if !ok || b.queryState.entry == nil || !b.queryState.entry.IsDocumentOp() {
			t.Fatalf("expected /dossier to configure a document op")
		}
		// Swap in a fast mock Reporter so we exercise the full document-output
		// state machine and sendDocument upload without waiting on full dossier SQL.
		reg := *b.queryState.entry
		reg.Requires = dt.MakeSet(irt.Args(dispatch.MinutesAppQueryTypeLeader, dispatch.MinutesAppQueryTypeDocumentOutput))
		reg.Reporter = func(_ context.Context, _ *db.Connection, p reportui.Params) error {
			_, err := p.ToWriter.Write([]byte(strut.JOIN.WithConcat().Strings("# ", p.Name, "\n")))
			return err
		}
		b.queryState.entry = &reg

		mb.Update(msgUpdate("Alma Tyree", 0))
		if !tg.hasMethod("sendDocument") {
			t.Errorf("expected sendDocument for dossier, got texts:\n%s", strings.Join(tg.texts(), "\n"))
		}
		if b.queryState.inProgress {
			t.Errorf("expected queryState.inProgress to reset after dossier document output")
		}
	})

	t.Run("threaded_group_reply_without_mention", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("/menu", 77))
		mb.Update(cbUpdate("most-led", 77))
		mb.Update(msgUpdate("Bud Oliver", 77))
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Most led songs for **Bud Oliver**") {
			t.Errorf("threaded group selection failed, got:\n%s", joined)
		}
	})
}

func TestBotStateMachineEdgeCases(t *testing.T) {
	conn, ctx := testDBConn(t)

	t.Run("retry_then_succeed_then_second_search", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("songs", 0))
		mb.Update(msgUpdate("zzzznonexistentxyz", 0))
		if !strings.Contains(strings.Join(tg.texts(), "\n"), "attempt 1/3") {
			t.Fatalf("expected retry prompt, got:\n%s", strings.Join(tg.texts(), "\n"))
		}
		mb.Update(msgUpdate("Corinth", 0))
		if !strings.Contains(strings.Join(tg.texts(), "\n"), "Top leaders for song **32t**") {
			t.Fatalf("expected song result on retry, got:\n%s", strings.Join(tg.texts(), "\n"))
		}

		tg.reset()
		mb.Update(msgUpdate("most-led", 0))
		mb.Update(msgUpdate("Bud Oliver", 0))
		if !strings.Contains(strings.Join(tg.texts(), "\n"), "Most led songs for **Bud Oliver**") {
			t.Errorf("second search after retry failed, got:\n%s", strings.Join(tg.texts(), "\n"))
		}
	})

	t.Run("max_attempts_resets_cleanly", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("songs", 0))
		mb.Update(msgUpdate("zzzzbad1", 0))
		mb.Update(msgUpdate("zzzzbad2", 0))
		mb.Update(msgUpdate("zzzzbad3", 0))
		if !strings.Contains(strings.Join(tg.texts(), "\n"), "starting over") {
			t.Fatalf("expected starting over after 3 failures, got:\n%s", strings.Join(tg.texts(), "\n"))
		}

		tg.reset()
		mb.Update(msgUpdate("songs", 0))
		mb.Update(msgUpdate("Corinth", 0))
		if !strings.Contains(strings.Join(tg.texts(), "\n"), "Top leaders for song **32t**") {
			t.Errorf("search after max-attempts reset failed, got:\n%s", strings.Join(tg.texts(), "\n"))
		}
	})

	t.Run("non_input_update_mid_prompt_does_not_skip_requirement", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("leader-share", 0))
		// Unrelated update (e.g. reaction/non-message) must not skip the active prompt.
		mb.Update(&etron.Update{ID: 555})

		b, ok := mb.bots.Load(0)
		if !ok {
			t.Fatal("missing default bot")
		}
		if !b.queryState.inProgress {
			t.Fatal("expected query to remain in progress after unrelated update")
		}
		if b.queryState.has.Len() != 0 {
			t.Fatalf("expected no requirements marked satisfied before user input, got %d", b.queryState.has.Len())
		}

		// Provide answers in whichever order discoverNext prompted.
		for range 2 {
			texts := tg.texts()
			last := texts[len(texts)-1]
			switch {
			case strings.Contains(last, "which singer"):
				mb.Update(msgUpdate("Sam Kleinman", 0))
			case strings.Contains(last, "which year"):
				mb.Update(msgUpdate("2023, 2024", 0))
			default:
				t.Fatalf("unexpected prompt: %q", last)
			}
		}
		joined := strings.Join(tg.texts(), "\n")
		if !strings.Contains(joined, "Sam Kleinman") || !strings.Contains(joined, "Share of Leads") {
			t.Errorf("expected leader-share results, got:\n%s", joined)
		}
	})

	t.Run("edited_message_answers_prompt", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("songs", 0))
		mb.Update(&etron.Update{
			EditedMessage: &etron.Message{
				ID:   2,
				From: &etron.User{ID: 42, Username: "tester"},
				Chat: etron.Chat{ID: 12345, Type: "private"},
				Text: "Corinth",
			},
		})
		if !strings.Contains(strings.Join(tg.texts(), "\n"), "Top leaders for song **32t**") {
			t.Errorf("edited message failed to satisfy prompt, got:\n%s", strings.Join(tg.texts(), "\n"))
		}
	})

	t.Run("non_messenger_op_rejected_cleanly", func(t *testing.T) {
		mb, tg := newTestBotWithDB(t, conn, ctx)
		mb.Update(msgUpdate("exit", 0))
		mb.Update(msgUpdate("Bud Oliver", 0))
		joined := strings.Join(tg.texts(), "\n")
		if strings.Contains(joined, "got error") {
			t.Errorf("non-messenger op should not enter renderResults error path, got:\n%s", joined)
		}
	})

	t.Run("concurrent_updates_safe_under_race", func(t *testing.T) {
		mb, _ := newTestBotWithDB(t, conn, ctx)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if idx%2 == 0 {
					mb.Update(msgUpdate("/menu", 0))
				} else {
					mb.Update(cbUpdate("songs", 0))
				}
			}(i)
		}
		wg.Wait()
		// After concurrent chatter, reset and ensure search works cleanly.
		mb.Update(msgUpdate("/reset", 0))
		mb.Update(msgUpdate("songs", 0))
		mb.Update(msgUpdate("Corinth", 0))
	})
}
