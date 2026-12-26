package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/client"
)

var shopID = uuid.MustParse("11111111-1111-1111-1111-111111111111")

// testAPI serves the header's calls: the own account and the project `shop`.
func testAPI(t *testing.T) *client.ClientWithResponses {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /account", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(client.AccountPermissionsResponse{Data: []client.AccountPermission{{
			Account: client.Account{Id: uuid.New(), Email: "jane@example.com", Name: "Jane", Type: client.USER, Status: "ACTIVE"},
			PermissionsScope: client.PermissionsScopes{
				{ProjectId: uuid.New(), Permissions: []string{"other/perm"}},
				{ProjectId: shopID, Permissions: []string{"project/view", "project/manage"}},
			},
		}}})
	})
	mux.HandleFunc("GET /project/{slug}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(client.Project{Id: shopID, Slug: r.PathValue("slug"), Name: "Shop"})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)
	return api
}

// fakeView serves rows by page and records every query. Set failing to make it fail.
type fakeView struct {
	View
	mu      sync.Mutex
	queries []Query
	failing atomic.Bool
}

func (f *fakeView) asked() []Query {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Query(nil), f.queries...)
}

func newFakeView(total int, name func(i int) string) *fakeView {
	f := &fakeView{}
	f.View = View{
		Name:  "things",
		Title: "Things",
		Columns: []Column{
			{Title: "NAME", Key: "name"},
			{Title: "KIND", Key: "kind"},
		},
		Filters: []string{"status"},
		Fetch: func(ctx context.Context, q Query) (Page, error) {
			f.mu.Lock()
			f.queries = append(f.queries, q)
			f.mu.Unlock()
			if f.failing.Load() {
				return Page{}, errors.New("API error 503: down")
			}
			var rows []Row
			for i := (q.Page - 1) * q.PerPage; i < min(q.Page*q.PerPage, total); i++ {
				rows = append(rows, Row{"id": fmt.Sprint(i), "name": name(i), "kind": "db"})
			}
			return Page{Rows: rows, Total: total}, nil
		},
	}
	return f
}

func rowNames(i int) string { return fmt.Sprintf("thing-%03d", i) }

// settle runs cmd and feeds its message back, and the commands that follow. A
// command that does not answer within a moment is the clock: it is dropped.
func settle(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				settle(m, c)
			}
			return
		}
		_, next := m.Update(msg)
		settle(m, next)
	case <-time.After(150 * time.Millisecond):
	}
}

func send(m *Model, msgs ...tea.Msg) {
	for _, msg := range msgs {
		_, cmd := m.Update(msg)
		settle(m, cmd)
	}
}

func typ(m *Model, s string) {
	for _, r := range s {
		send(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func press(m *Model, code rune) { send(m, tea.KeyPressMsg{Code: code}) }

// start builds the app on a screen of the given size, and loads it.
func start(t *testing.T, w, h int, v View) *Model {
	t.Helper()
	m := New(testAPI(t), "shop", v)
	send(m, tea.WindowSizeMsg{Width: w, Height: h})
	settle(m, m.Init())
	return m
}

func frame(m *Model) string { return ansi.Strip(m.View().Content) }

func TestInit_LoadsHeaderAndProjects(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 24, f.View)

	lines := strings.Split(frame(m), "\n")
	require.Contains(t, lines[0], "jane@example.com")
	require.Contains(t, lines[0], "project: shop")
	require.Contains(t, lines[0], "project/view,project/manage")
	require.NotContains(t, lines[0], "other/perm")
	require.Contains(t, lines[0], "API ok")
	require.Contains(t, frame(m), "thing-000")
	require.Contains(t, frame(m), "thing-002")
	require.Equal(t, []Query{{Project: "shop", Page: 1, PerPage: 100}}, f.asked())
}

func TestHeader_NoCurrentProject(t *testing.T) {
	m := New(testAPI(t), "", newFakeView(1, rowNames).View)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 24})
	settle(m, m.Init())

	require.Contains(t, strings.Split(frame(m), "\n")[0], "project: none")
}

func TestFrames_FitTheScreen(t *testing.T) {
	long := func(i int) string { return strings.Repeat("very-long-name-", 10) + fmt.Sprint(i) }
	for _, size := range [][2]int{{80, 24}, {160, 50}} {
		w, h := size[0], size[1]
		for _, tc := range []struct {
			name  string
			setup func(f *fakeView) bool // returns whether to load first
			words []string
		}{
			{"empty", func(f *fakeView) bool { return true }, []string{"No rows"}},
			{"loading", func(f *fakeView) bool { return false }, []string{"Loading"}},
			{"failed", func(f *fakeView) bool { f.failing.Store(true); return true }, []string{"Failed", "503"}},
		} {
			t.Run(fmt.Sprintf("%dx%d %s", w, h, tc.name), func(t *testing.T) {
				f := newFakeView(0, rowNames)
				load := tc.setup(f)
				m := New(testAPI(t), "shop", f.View)
				send(m, tea.WindowSizeMsg{Width: w, Height: h})
				if load {
					settle(m, m.Init())
				}
				for _, word := range tc.words {
					require.Contains(t, frame(m), word)
				}
				requireFits(t, m, w, h)
			})
		}
		t.Run(fmt.Sprintf("%dx%d rows", w, h), func(t *testing.T) {
			m := start(t, w, h, newFakeView(200, long).View)
			requireFits(t, m, w, h)
			for range 30 {
				press(m, tea.KeyDown)
			}
			requireFits(t, m, w, h)
			require.Contains(t, frame(m), "NAME")
		})
	}
}

func requireFits(t *testing.T, m *Model, w, h int) {
	t.Helper()
	lines := strings.Split(frame(m), "\n")
	require.LessOrEqual(t, len(lines), h)
	for _, line := range lines {
		require.LessOrEqual(t, ansi.StringWidth(line), w, line)
	}
}

func TestKeys_ColonGoesToScreen(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 24, f.View)

	typ(m, ":nope")
	press(m, tea.KeyEnter)
	require.Contains(t, frame(m), "unknown screen")

	typ(m, ":things")
	press(m, tea.KeyEnter)
	require.NotContains(t, frame(m), "unknown screen")
	require.Contains(t, frame(m), "thing-000")

	typ(m, ":q")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	requireQuit(t, cmd)
}

func TestKeys_CtrlCQuits(t *testing.T) {
	m := start(t, 120, 24, newFakeView(1, rowNames).View)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	requireQuit(t, cmd)
}

func requireQuit(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	require.NotNil(t, cmd)
	require.IsType(t, tea.QuitMsg{}, cmd())
}

func TestKeys_SlashFiltersLoadedRows(t *testing.T) {
	f := newFakeView(3, func(i int) string { return []string{"orders-db", "users-db", "orders-cache"}[i] })
	m := start(t, 120, 24, f.View)

	typ(m, "/ORD")
	press(m, tea.KeyEnter)
	require.Contains(t, frame(m), "orders-db")
	require.Contains(t, frame(m), "orders-cache")
	require.NotContains(t, frame(m), "users-db")
	require.Len(t, f.asked(), 1)

	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "users-db")
	require.Len(t, f.asked(), 1)
}

func TestKeys_SlashKeyValueUsesAPIFilter(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 24, f.View)

	typ(m, "/status=FAILED")
	press(m, tea.KeyEnter)
	asked := f.asked()
	require.Len(t, asked, 2)
	require.Equal(t, Query{Project: "shop", Page: 1, PerPage: 100, Filters: map[string]string{"status": "FAILED"}}, asked[1])
	require.Contains(t, frame(m), "status=FAILED")

	typ(m, "/bogus=1")
	press(m, tea.KeyEnter)
	require.Len(t, f.asked(), 2)
	require.Contains(t, frame(m), "unknown filter")
	require.Contains(t, frame(m), "status")

	press(m, tea.KeyEscape)
	require.Len(t, f.asked(), 3)
	require.Empty(t, f.asked()[2].Filters)
}

func TestKeys_DetailsAndYAML(t *testing.T) {
	f := newFakeView(1, rowNames)
	f.Fetch = func(ctx context.Context, q Query) (Page, error) {
		return Page{Total: 1, Rows: []Row{{"id": "1", "name": "orders", "new_field": "hello", "nested": map[string]any{"a": 1.0}}}}, nil
	}
	m := start(t, 120, 24, f.View)

	typ(m, "d")
	require.Contains(t, frame(m), "name: orders")
	require.Contains(t, frame(m), "new_field: hello")
	require.Contains(t, frame(m), `nested: {"a":1}`)
	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "NAME")

	typ(m, "y")
	require.Contains(t, frame(m), "new_field: hello")
	require.Contains(t, frame(m), "nested:")
	require.Contains(t, frame(m), "a: 1")
	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "NAME")

	press(m, tea.KeyEnter)
	require.Contains(t, frame(m), "new_field: hello")
	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "NAME")
}

func TestKeys_Help(t *testing.T) {
	m := start(t, 120, 40, newFakeView(1, rowNames).View)

	typ(m, "?")
	for _, word := range []string{"go to a screen", "filter", "details", "YAML", "sort", "back", "quit"} {
		require.Contains(t, frame(m), word)
	}
	press(m, tea.KeyEscape)
	require.Contains(t, frame(m), "NAME")
}

func TestSort_ByColumn(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 24, f.View)
	require.NotContains(t, frame(m), "▲")

	typ(m, "s")
	require.Contains(t, frame(m), "NAME▲")
	require.Equal(t, Query{Project: "shop", Page: 1, PerPage: 100, OrderField: "name"}, f.asked()[1])

	typ(m, "S")
	require.Contains(t, frame(m), "NAME▼")
	require.Equal(t, Query{Project: "shop", Page: 1, PerPage: 100, OrderField: "name", Desc: true}, f.asked()[2])

	typ(m, "s")
	require.Contains(t, frame(m), "KIND▼")
	require.Equal(t, "kind", f.asked()[3].OrderField)

	typ(m, "s")
	require.NotContains(t, frame(m), "▼")
	require.Empty(t, f.asked()[4].OrderField)
}

func TestPaging_LoadsMoreNearTheEnd(t *testing.T) {
	f := newFakeView(250, rowNames)
	m := start(t, 120, 24, f.View)
	require.Len(t, m.screen.rows, 100)

	for range 90 {
		press(m, tea.KeyDown)
	}
	require.Len(t, f.asked(), 1)

	for range 5 {
		press(m, tea.KeyDown)
	}
	require.Equal(t, []Query{{Project: "shop", Page: 1, PerPage: 100}, {Project: "shop", Page: 2, PerPage: 100}}, f.asked())
	require.Len(t, m.screen.rows, 200)

	press(m, tea.KeyEnd)
	press(m, tea.KeyEnd)
	require.Equal(t, Query{Project: "shop", Page: 3, PerPage: 100}, f.asked()[2])
	require.Len(t, m.screen.rows, 250)

	press(m, tea.KeyEnd)
	require.Len(t, f.asked(), 3)
}

func TestPaging_StopsAtAThousandRows(t *testing.T) {
	f := newFakeView(5000, rowNames)
	m := start(t, 120, 24, f.View)
	for range 15 {
		press(m, tea.KeyEnd)
	}
	require.Len(t, m.screen.rows, 1000)
	require.Len(t, f.asked(), 10)
	require.Contains(t, frame(m), "1000")
}

func TestRefresh_EveryFiveSecondsOneAtATime(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 24, f.View)
	require.Len(t, f.asked(), 1)

	send(m, tickMsg{})
	require.Len(t, f.asked(), 1, "not due yet")

	m.screen.lastAttempt = time.Now().Add(-6 * time.Second)
	_, first := m.Update(tickMsg{})
	_, second := m.Update(tickMsg{})
	settle(m, first)
	settle(m, second)
	require.Equal(t, []Query{{Project: "shop", Page: 1, PerPage: 100}, {Project: "shop", Page: 1, PerPage: 100}}, f.asked(), "one request in flight at a time")

	typ(m, ":")
	m.screen.lastAttempt = time.Now().Add(-6 * time.Second)
	send(m, tickMsg{})
	require.Len(t, f.asked(), 2, "paused while a prompt is open")

	press(m, tea.KeyEscape)
	send(m, tickMsg{})
	require.Len(t, f.asked(), 3)
}

func TestRefresh_AsksForTheRowsLoaded(t *testing.T) {
	f := newFakeView(250, rowNames)
	m := start(t, 120, 24, f.View)
	press(m, tea.KeyEnd)
	require.Len(t, m.screen.rows, 200)

	m.screen.lastAttempt = time.Now().Add(-6 * time.Second)
	send(m, tickMsg{})
	require.Equal(t, Query{Project: "shop", Page: 1, PerPage: 200}, f.asked()[2])
	require.Len(t, m.screen.rows, 200)
}

func TestRefresh_FailureKeepsRowsAndSlowsDown(t *testing.T) {
	f := newFakeView(3, rowNames)
	m := start(t, 120, 24, f.View)
	require.Equal(t, 5*time.Second, m.interval())

	f.failing.Store(true)
	var intervals []time.Duration
	for range 6 {
		m.screen.lastAttempt = time.Now().Add(-61 * time.Second)
		send(m, tickMsg{})
		intervals = append(intervals, m.interval())
	}
	require.Equal(t, []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second, 60 * time.Second}, intervals)
	require.Contains(t, frame(m), "thing-000")
	require.Contains(t, frame(m), "refresh failed")
	require.Contains(t, frame(m), "ago")
	require.Contains(t, strings.Split(frame(m), "\n")[0], "API failing")

	m.screen.loadedAt = time.Now().Add(-90 * time.Second)
	require.Contains(t, frame(m), "1m")

	f.failing.Store(false)
	m.screen.lastAttempt = time.Now().Add(-61 * time.Second)
	send(m, tickMsg{})
	require.Equal(t, 5*time.Second, m.interval())
	require.NotContains(t, frame(m), "refresh failed")
	require.Contains(t, strings.Split(frame(m), "\n")[0], "API ok")
}

func TestStatus_ColourAndWord(t *testing.T) {
	statuses := []string{"AVAILABLE", "FAILED", "QUEUED", "DISABLED", "WEIRD_NEW"}
	f := newFakeView(len(statuses), func(i int) string { return statuses[i] })
	f.Columns = []Column{{Title: "NAME", Key: "name"}, {Title: "STATUS", Key: "name", Status: true}}
	m := start(t, 120, 24, f.View)

	raw := m.View().Content
	for status, colour := range map[string]color.Color{
		"AVAILABLE": statusGreen,
		"FAILED":    statusRed,
		"QUEUED":    statusYellow,
		"DISABLED":  statusGrey,
		"WEIRD_NEW": statusGrey,
	} {
		require.Contains(t, frame(m), status)
		require.Contains(t, raw, lipgloss.NewStyle().Foreground(colour).Render(status), status)
	}
}

func TestControlCharactersAreRemoved(t *testing.T) {
	f := newFakeView(1, rowNames)
	f.Fetch = func(ctx context.Context, q Query) (Page, error) {
		return Page{Total: 1, Rows: []Row{{"id": "1", "name": "ev\x1b[2Jil\x07", "kind": "a\nb"}}}, nil
	}
	m := start(t, 120, 24, f.View)
	require.Contains(t, frame(m), "ev[2Jil")
	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.NotContains(t, m.View().Content, "\x07")

	typ(m, "d")
	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.Contains(t, frame(m), "kind: ab")
	press(m, tea.KeyEscape)
	typ(m, "y")
	require.NotContains(t, m.View().Content, "\x1b[2J")
	press(m, tea.KeyEscape)

	f.Fetch = func(ctx context.Context, q Query) (Page, error) {
		return Page{}, errors.New("bad\x1b[2Jthing")
	}
	m = start(t, 120, 24, f.View)
	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.Contains(t, frame(m), "bad[2Jthing")
}

func TestControlCharactersAreRemovedFromTheHeader(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /account", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(client.AccountPermissionsResponse{Data: []client.AccountPermission{{
			Account: client.Account{Id: uuid.New(), Email: "ja\x1b[2Jne@example.com", Type: client.USER, Status: "ACTIVE"},
		}}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	m := New(api, "", newFakeView(1, rowNames).View)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 24})
	settle(m, m.Init())
	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.Contains(t, frame(m), "ja[2Jne@example.com")
}

func TestHeader_UnknownAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	t.Cleanup(srv.Close)
	api, err := client.NewClientWithResponses(srv.URL)
	require.NoError(t, err)

	m := New(api, "shop", newFakeView(1, rowNames).View)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 24})
	settle(m, m.Init())
	require.Contains(t, strings.Split(frame(m), "\n")[0], "unknown account")
	require.Contains(t, frame(m), "thing-000")
}

func TestKeys_DetailsWrapLongValues(t *testing.T) {
	long := strings.Repeat("0123456789", 20)
	f := newFakeView(1, rowNames)
	f.Fetch = func(ctx context.Context, q Query) (Page, error) {
		return Page{Total: 1, Rows: []Row{{"id": "1", "name": "orders", "error": long}}}, nil
	}
	m := start(t, 80, 24, f.View)

	typ(m, "d")
	requireFits(t, m, 80, 24)
	require.Contains(t, strings.ReplaceAll(frame(m), "\n", ""), long)
}

func TestRefresh_KeepsPagesAlignedWhenTheTotalGrows(t *testing.T) {
	f := newFakeView(250, rowNames)
	m := start(t, 120, 24, f.View)
	press(m, tea.KeyEnd)
	press(m, tea.KeyEnd)
	require.Len(t, m.screen.rows, 250)

	grown := newFakeView(300, rowNames)
	m.screen.view.Fetch = grown.Fetch
	m.screen.lastAttempt = time.Now().Add(-6 * time.Second)
	send(m, tickMsg{})
	require.Equal(t, 300, grown.asked()[0].PerPage, "a whole number of pages, so the next page starts where the rows end")

	press(m, tea.KeyEnd)
	ids := map[any]bool{}
	for _, r := range m.screen.rows {
		ids[r["id"]] = true
	}
	require.Len(t, m.screen.rows, 300)
	require.Len(t, ids, 300, "no row twice")
}
