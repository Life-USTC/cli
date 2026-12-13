package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/charmbracelet/x/ansi"
	"github.com/fatih/color"
)

func TestSearchResultFromInputs(t *testing.T) {
	m := newTableModel(SearchTable{Form: SearchForm{Title: "Courses", Search: "math", Limit: 15}})
	result, err := m.resultFromInputs()
	if err != nil {
		t.Fatal(err)
	}
	if result.Search != "math" || result.Limit != 15 {
		t.Fatalf("result = %#v", result)
	}
}

func TestSearchResultDefaultsLimit(t *testing.T) {
	m := newTableModel(SearchTable{Form: SearchForm{Title: "Courses"}})
	m.inputs[1].SetValue("")
	result, err := m.resultFromInputs()
	if err != nil {
		t.Fatal(err)
	}
	if result.Limit != 20 {
		t.Fatalf("limit = %d, want 20", result.Limit)
	}
}

func TestSearchResultRejectsInvalidLimit(t *testing.T) {
	m := newTableModel(SearchTable{Form: SearchForm{Title: "Courses"}})
	for _, raw := range []string{"many", "-1", "0", "101"} {
		m.inputs[1].SetValue(raw)
		if _, err := m.resultFromInputs(); err == nil {
			t.Errorf("expected invalid limit error for %q", raw)
		}
	}
}

func TestSearchTablePageBound(t *testing.T) {
	m := newTableModel(SearchTable{})
	m.result = TableResult{Page: 99, Total: 5000}
	m.query.Limit = 20
	if !m.canPageNext() {
		t.Fatal("expected page 100 to be available")
	}
	m.result.Page++
	if m.canPageNext() {
		t.Fatal("the academic catalog rejects pages after 100")
	}
}

func TestSearchViewFitsWindowWidths(t *testing.T) {
	for _, width := range []int{24, 30, 40, 80, 120} {
		m := newTableModel(SearchTable{
			Form: SearchForm{
				Title:       "Section Search",
				Description: "Search by course name, section code, teacher, or leave blank for recent results.",
				SearchLabel: "Section",
				Limit:       20,
			},
		})
		updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
		rendered := updated.(tableModel).searchView()
		if renderedWidth := lipgloss.Width(rendered); renderedWidth > width {
			t.Fatalf("rendered width = %d, want <= %d", renderedWidth, width)
		}
	}
}

func TestSearchViewCompactsForShortWindows(t *testing.T) {
	m := newTableModel(SearchTable{
		Form: SearchForm{
			Title:       "Teacher Search",
			Description: "Search by teacher name, code, department, or leave blank for recent results.",
			SearchLabel: "Teacher",
			Limit:       20,
		},
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	rendered := updated.(tableModel).searchView()
	if renderedHeight := lipgloss.Height(rendered); renderedHeight > 12 {
		t.Fatalf("rendered height = %d, want <= 12", renderedHeight)
	}
}

func TestSearchTableSubmitsAndShowsResults(t *testing.T) {
	var got SearchResult
	m := newTableModel(SearchTable{
		Form: SearchForm{Title: "Course Search", SearchLabel: "Course", Search: "math", Limit: 2},
		Columns: []output.Column{
			{Header: "Code", Key: "code"},
			{Header: "Name", Key: "namePrimary"},
		},
		Fetch: func(result SearchResult) (TableResult, error) {
			got = result
			return TableResult{
				Rows: []map[string]any{
					{"code": "MATH101", "namePrimary": "Calculus"},
					{"code": "MATH202", "namePrimary": "Linear Algebra"},
				},
				Total: 2,
				Page:  1,
			}, nil
		},
	})
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(tableModel)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(tableModel)
	if m.mode != tableModeLoading {
		t.Fatalf("mode = %v, want loading", m.mode)
	}
	msg := cmd().(tableFetchMsg)
	updated, _ = m.Update(msg)
	m = updated.(tableModel)

	if got.Search != "math" || got.Limit != 2 {
		t.Fatalf("fetch query = %#v", got)
	}
	rendered := m.View().Content
	if m.mode != tableModeResults || !strings.Contains(rendered, "Calculus") || !strings.Contains(rendered, "/ edit search") {
		t.Fatalf("results view did not render expected content:\n%s", rendered)
	}
}

func TestSearchTableEditReturnsToSearchWithoutQuitting(t *testing.T) {
	m := newTableModel(SearchTable{
		Form:    SearchForm{Title: "Teacher Search", SearchLabel: "Teacher"},
		Columns: []output.Column{{Header: "Name", Key: "namePrimary"}},
		Fetch: func(SearchResult) (TableResult, error) {
			return TableResult{Rows: []map[string]any{{"namePrimary": "Ada"}}}, nil
		},
	})
	m.mode = tableModeResults
	updated, cmd := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = updated.(tableModel)
	if cmd != nil {
		t.Fatal("edit should not quit or fetch")
	}
	if m.mode != tableModeSearch {
		t.Fatalf("mode = %v, want search", m.mode)
	}
	if m.focus != 0 || !m.inputs[0].Focused() {
		t.Fatalf("focus = %d, search focused = %v", m.focus, m.inputs[0].Focused())
	}
}

func TestSearchTableEnterSelectsHighlightedRow(t *testing.T) {
	m := newTableModel(SearchTable{
		OnSelect: func(map[string]any) error { return nil },
	})
	m.mode = tableModeResults
	m.selected = 1
	m.result.Rows = []map[string]any{
		{"jwId": float64(101)},
		{"jwId": float64(202)},
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(tableModel)
	if cmd == nil {
		t.Fatal("enter should quit the TUI before opening the selected result")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("enter command = %T, want tea.QuitMsg", cmd())
	}
	if got := m.selection["jwId"]; got != float64(202) {
		t.Fatalf("selected jwId = %v, want 202", got)
	}
}

func TestSearchTableNoColorKeepsSelectionVisible(t *testing.T) {
	previousNoColor, previousTerminal := output.Current.NoColor, color.NoColor
	t.Cleanup(func() {
		output.Current.NoColor, color.NoColor = previousNoColor, previousTerminal
	})
	for _, fromFlag := range []bool{true, false} {
		output.Current.NoColor, color.NoColor = fromFlag, !fromFlag
		m := newTableModel(SearchTable{
			Columns:  []output.Column{{Header: "Code", Key: "code"}},
			OnSelect: func(map[string]any) error { return nil },
		})
		m.mode = tableModeResults
		m.result = TableResult{Rows: []map[string]any{{"code": "MATH101"}, {"code": "MATH202"}}}
		before := m.View()
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		after := updated.View()
		if !before.AltScreen || !after.AltScreen || ansi.Strip(before.Content) != ansi.Strip(after.Content) {
			t.Fatal("moving the selection changed the result layout")
		}
		if !strings.Contains(before.Content, "\x1b[7mMATH101") || !strings.Contains(after.Content, "\x1b[7mMATH202") {
			t.Fatalf("no reverse-video selection after moving down (flag=%t): %q", fromFlag, after.Content)
		}
		selected, _ := updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if got := selected.(tableModel).selection["code"]; got != "MATH202" {
			t.Fatalf("selected %v, want MATH202", got)
		}
	}
}

func TestSearchTableResizeKeepsSelectionVisible(t *testing.T) {
	m := newTableModel(SearchTable{
		Columns:  []output.Column{{Header: "Code", Key: "code"}},
		OnSelect: func(map[string]any) error { return nil },
	})
	m.mode = tableModeResults
	m.result.Rows = []map[string]any{{"code": "MATH101"}, {"code": "MATH202"}}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	for _, height := range []int{12, 22} {
		updated, _ = updated.Update(tea.WindowSizeMsg{Width: 44, Height: height})
		screen := ansi.Strip(updated.View().Content)
		if !strings.Contains(screen, "MATH202") || strings.Contains(screen, "MATH101") != (height == 22) {
			t.Fatalf("wrong rows at height %d:\n%s", height, screen)
		}
		selected, _ := updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if got := selected.(tableModel).selection["code"]; got != "MATH202" {
			t.Fatalf("selected %v after resize, want MATH202", got)
		}
	}
}

func TestSearchTableCanPageInsideResults(t *testing.T) {
	var got SearchResult
	m := newTableModel(SearchTable{
		Form:    SearchForm{Title: "Course Search", SearchLabel: "Course", Limit: 20},
		Columns: []output.Column{{Header: "Code", Key: "code"}},
		Fetch: func(result SearchResult) (TableResult, error) {
			got = result
			return TableResult{
				Rows:  []map[string]any{{"code": "MATH202"}},
				Total: 50,
				Page:  result.Page,
			}, nil
		},
	})
	m.mode = tableModeResults
	m.query = SearchResult{Limit: 20}
	m.result = TableResult{
		Rows:  []map[string]any{{"code": "MATH101"}},
		Total: 50,
		Page:  1,
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = updated.(tableModel)
	if m.mode != tableModeLoading || cmd == nil {
		t.Fatalf("mode = %v, cmd nil = %v", m.mode, cmd == nil)
	}
	msg := cmd().(tableFetchMsg)
	updated, _ = m.Update(msg)
	m = updated.(tableModel)
	if got.Page != 2 || m.result.Page != 2 {
		t.Fatalf("page request = %d, result page = %d; want 2", got.Page, m.result.Page)
	}
}

func TestSearchTableResultsFitCompactWindow(t *testing.T) {
	m := newTableModel(SearchTable{
		Form: SearchForm{Title: "Section Search", SearchLabel: "Section"},
		Columns: []output.Column{
			{Header: "Code", Key: "code"},
			{Header: "Course", Key: "course.namePrimary"},
			{Header: "Semester", Key: "semester.name"},
			{Header: "ID", Key: "id"},
		},
		Fetch: func(SearchResult) (TableResult, error) {
			return TableResult{}, nil
		},
		OnSelect: func(map[string]any) error { return nil },
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	m = updated.(tableModel)
	m.mode = tableModeResults
	m.query = SearchResult{Search: "calculus", Limit: 20}
	m.result = TableResult{
		Rows: []map[string]any{
			{
				"code":     "SECTION-001",
				"course":   map[string]any{"namePrimary": "A very long course name that needs truncation"},
				"semester": map[string]any{"name": "Spring 2026"},
				"id":       "section-id",
			},
		},
		Total: 1,
		Page:  1,
	}

	rendered := m.View().Content
	if renderedWidth := lipgloss.Width(rendered); renderedWidth > 40 {
		t.Fatalf("rendered width = %d, want <= 40\n%s", renderedWidth, rendered)
	}
	if renderedHeight := lipgloss.Height(rendered); renderedHeight > 12 {
		t.Fatalf("rendered height = %d, want <= 12\n%s", renderedHeight, rendered)
	}
	if !strings.Contains(rendered, "enter open") {
		t.Fatalf("compact results did not show the selection action:\n%s", rendered)
	}
}

func TestSearchTableSelectedCJKRowDoesNotWrapWithColor(t *testing.T) {
	m := newTableModel(SearchTable{
		Columns: []output.Column{
			{Header: "Code", Key: "code"},
			{Header: "Name", Key: "namePrimary"},
			{Header: "Level", Key: "educationLevel.name"},
			{Header: "JW ID", Key: "jwId"},
		},
		OnSelect: func(map[string]any) error { return nil },
	})
	m.mode = tableModeResults
	m.result = TableResult{
		Rows: []map[string]any{
			{
				"code":           "MATH101",
				"namePrimary":    "数学分析(B1)",
				"educationLevel": map[string]any{"name": "Undergraduate"},
				"jwId":           "course-jw-id-1",
			},
			{
				"code":           "MATH102",
				"namePrimary":    "线性代数(A)",
				"educationLevel": map[string]any{"name": "Undergraduate"},
				"jwId":           "course-jw-id-2",
			},
		},
		Total: 2,
		Page:  1,
	}

	for _, size := range []struct {
		width  int
		height int
	}{
		{width: 80, height: 24},
		{width: 40, height: 12},
	} {
		updated, _ := m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		sized := updated.(tableModel)
		sized.noColor = false
		selected := sized.View().Content
		sized.selected = len(sized.result.Rows)
		unselected := sized.View().Content
		if selectedHeight, unselectedHeight := lipgloss.Height(selected), lipgloss.Height(unselected); selectedHeight != unselectedHeight {
			t.Fatalf("%dx%d selected view height = %d, unselected view height = %d\nselected:\n%s\nunselected:\n%s", size.width, size.height, selectedHeight, unselectedHeight, selected, unselected)
		}
		if selectedHeight := lipgloss.Height(selected); selectedHeight > size.height {
			t.Fatalf("%dx%d selected view height = %d\n%s", size.width, size.height, selectedHeight, selected)
		}
		if selectedWidth := lipgloss.Width(selected); selectedWidth > size.width {
			t.Fatalf("%dx%d selected view width = %d\n%s", size.width, size.height, selectedWidth, selected)
		}
	}
}

func TestSearchTableErrorFitsCompactWindow(t *testing.T) {
	m := newTableModel(SearchTable{
		Form:    SearchForm{Title: "Course Search", SearchLabel: "Course"},
		Columns: []output.Column{{Header: "Code", Key: "code"}},
	})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	m = updated.(tableModel)
	m.mode = tableModeResults
	m.query = SearchResult{Limit: 20}
	m.err = `Get "http://127.0.0.1:1/api/catalog/courses?limit=20": dial tcp 127.0.0.1:1: socket: operation not permitted`

	rendered := m.View().Content
	if renderedWidth := lipgloss.Width(rendered); renderedWidth > 40 {
		t.Fatalf("rendered width = %d, want <= 40\n%s", renderedWidth, rendered)
	}
	if renderedHeight := lipgloss.Height(rendered); renderedHeight > 12 {
		t.Fatalf("rendered height = %d, want <= 12\n%s", renderedHeight, rendered)
	}
}
