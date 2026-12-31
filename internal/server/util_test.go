package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestPriorityRank(t *testing.T) {
	if priorityRank("P0") != 0 || priorityRank("P3") != 3 || priorityRank("x") != 99 {
		t.Fatalf("priorityRank unexpected")
	}
}

func TestNormalizeTag(t *testing.T) {
	if normalizeTag("a b ") != "a-b" {
		t.Fatalf("normalizeTag failed")
	}
}

func TestTrimQuotes(t *testing.T) {
	if trimQuotes("\"x\"") != "x" {
		t.Fatalf("trimQuotes failed")
	}
	if trimQuotes("x") != "x" {
		t.Fatalf("trimQuotes no-op failed")
	}
}

func TestActiveFromPath(t *testing.T) {
	if activeFromPath("/open?x=1") != "open" {
		t.Fatalf("activeFromPath open failed")
	}
	if activeFromPath("/") != "home" {
		t.Fatalf("activeFromPath home failed")
	}
}

func TestExtractURLs(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"No URLs here", 0},
		{"Check https://example.com for details", 1},
		{"See https://foo.com and http://bar.org", 2},
		{"Same URL: https://test.com and https://test.com", 1}, // deduplicate
		{"URL with trailing punct: https://example.com.", 1},
	}

	for _, tt := range tests {
		urls := extractURLs(tt.input)
		if len(urls) != tt.want {
			t.Errorf("extractURLs(%q) = %d URLs, want %d", tt.input, len(urls), tt.want)
		}
	}
}

func TestSummaryTokens(t *testing.T) {
	for in, want := range map[string][]string{
		"":                          nil,
		" see  http://localhost/a ": {"see", "http://localhost/a"},
		"TCP/IP and /etc/hosts":     {"TCP/IP", "and", "/etc/hosts"},
		"a / b / / c":               {"a /", "b / /", "c"},
		"+tag / a":                  {"+tag", " /", "a"},
		"/ a":                       {" /", "a"},
	} {
		if got := summaryTokens(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDstask_SlashInSummary(t *testing.T) {
	s, post, _ := newDstaskTestServer(t, t.TempDir())
	titles := []string{"TCP/IP and /etc/hosts", "tea / coffee", "see https://example.com/a/b"}
	for _, title := range titles {
		post("/tasks", url.Values{"summary": {title}, "tags": {"x"}, "notes": {"note"}})
	}
	for i, title := range titles {
		id := strconv.Itoa(i + 1)
		task := s.findTask("admin", id, id)
		if str(task["summary"]) != title || len(taskTags(task)) != 1 || strings.TrimSpace(str(task["notes"])) != "note" {
			t.Errorf("%q: %v", title, task)
		}
	}
	post("/templates", url.Values{"summary": {"either / or"}, "tags": {"x"}})
	if task := s.findTask("admin", "4", "show-templates"); str(task["summary"]) != "either / or" || len(taskTags(task)) != 1 {
		t.Errorf("template: %v", task)
	}
}

func TestGenerateCSRFToken(t *testing.T) {
	// Test that tokens are generated and are unique
	token1, err := generateCSRFToken()
	if err != nil {
		t.Fatalf("generateCSRFToken() failed: %v", err)
	}
	if token1 == "" {
		t.Fatalf("generateCSRFToken() returned empty token")
	}
	if len(token1) < 10 {
		t.Fatalf("generateCSRFToken() returned token too short: %d chars", len(token1))
	}

	// Generate another token - should be different
	token2, err := generateCSRFToken()
	if err != nil {
		t.Fatalf("generateCSRFToken() failed on second call: %v", err)
	}
	if token1 == token2 {
		t.Fatalf("generateCSRFToken() returned same token twice (should be unique)")
	}
}

func TestStripANSI(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "plain text",
			input:    "Hello world",
			expected: "Hello world",
		},
		{
			name:     "ANSI color codes",
			input:    "\x1b[31mRed\x1b[0m text",
			expected: "Red text",
		},
		{
			name:     "ANSI escape sequence",
			input:    "\u001B[1mBold\u001B[0m text",
			expected: "Bold text",
		},
		{
			name:     "multiple ANSI codes",
			input:    "\x1b[32mGreen\x1b[0m and \x1b[33mYellow\x1b[0m",
			expected: "Green and Yellow",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := stripANSI(tt.input)
			if result != tt.expected {
				t.Errorf("stripANSI(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestValidateCSRFToken(t *testing.T) {
	// Generate a valid token
	token, err := generateCSRFToken()
	if err != nil {
		t.Fatalf("generateCSRFToken() failed: %v", err)
	}

	// Test with valid token in cookie
	req := httptest.NewRequest(http.MethodPost, "/tasks/batch", nil)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	valid := validateCSRFToken(req, token)
	if !valid {
		t.Errorf("validateCSRFToken() with valid token should return true")
	}

	// Test with mismatched token
	req2 := httptest.NewRequest(http.MethodPost, "/tasks/batch", nil)
	req2.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	otherToken, _ := generateCSRFToken()
	valid2 := validateCSRFToken(req2, otherToken)
	if valid2 {
		t.Errorf("validateCSRFToken() with mismatched token should return false")
	}

	// Test with missing cookie
	req3 := httptest.NewRequest(http.MethodPost, "/tasks/batch", nil)
	valid3 := validateCSRFToken(req3, token)
	if valid3 {
		t.Errorf("validateCSRFToken() with missing cookie should return false")
	}

	// Test with empty token in form
	req4 := httptest.NewRequest(http.MethodPost, "/tasks/batch", nil)
	req4.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	valid4 := validateCSRFToken(req4, "")
	if valid4 {
		t.Errorf("validateCSRFToken() with empty form token should return false")
	}

	// Test with empty cookie value
	req5 := httptest.NewRequest(http.MethodPost, "/tasks/batch", nil)
	req5.AddCookie(&http.Cookie{Name: "csrf_token", Value: ""})
	valid5 := validateCSRFToken(req5, token)
	if valid5 {
		t.Errorf("validateCSRFToken() with empty cookie value should return false")
	}
}

func TestBuildRowsFromTasksWithNotes(t *testing.T) {
	// Test that notes are extracted correctly
	tasks := []map[string]any{
		{
			"id":      "1",
			"status":  "active",
			"summary": "Test task",
			"notes":   "This is a note\nwith multiple lines",
		},
		{
			"id":      "2",
			"status":  "pending",
			"summary": "Another task",
			"notes":   "",
		},
		{
			"id":          "3",
			"status":      "active",
			"summary":     "Task with annotations",
			"annotations": "Some annotations",
		},
		{
			"id":      "4",
			"status":  "pending",
			"summary": "Task without notes",
		},
	}

	rows := buildRowsFromTasks(tasks, "")
	if len(rows) != 4 { // All tasks should be included (resolved are filtered out, but we have no resolved tasks)
		t.Fatalf("expected 4 rows, got %d", len(rows))
	}

	// Check task 1 has notes
	found := false
	for _, r := range rows {
		if r["id"] == "1" {
			found = true
			notes := r["notes"]
			expected := "This is a note\nwith multiple lines"
			if notes != expected {
				t.Fatalf("expected notes %q, got %q", expected, notes)
			}
			break
		}
	}
	if !found {
		t.Fatalf("task 1 not found in rows")
	}

	// Check task 2 has empty notes
	found = false
	for _, r := range rows {
		if r["id"] == "2" {
			found = true
			notes := r["notes"]
			if notes != "" {
				t.Fatalf("expected empty notes, got %q", notes)
			}
			break
		}
	}
	if !found {
		t.Fatalf("task 2 not found in rows")
	}

	// Check task 3 uses "annotations" field
	found = false
	for _, r := range rows {
		if r["id"] == "3" {
			found = true
			notes := r["notes"]
			if notes != "Some annotations" {
				t.Fatalf("expected 'Some annotations', got %q", notes)
			}
			break
		}
	}
	if !found {
		t.Fatalf("task 3 not found in rows")
	}
}

func TestSortRowsMaps_BySummaryAsc(t *testing.T) {
	rows := []map[string]string{
		{"id": "2", "summary": "b"},
		{"id": "1", "summary": "a"},
	}
	SortRowsMaps(rows, "summary", "asc")
	if rows[0]["summary"] != "a" {
		t.Fatalf("expected a first, got %v", rows[0]["summary"])
	}
}

func TestLinkifyURLs(t *testing.T) {
	in := "see https://example.com"
	out := linkifyURLs(in)
	if string(out) == in || string(out) == "" {
		t.Fatalf("expected linkify to wrap URL in anchor")
	}
}

func TestRenderMarkdown_Sanitization(t *testing.T) {
	cases := map[string]string{
		"script":              "<script>alert(1)</script>**bold**",
		"event handler":       "text <img src=x onerror=alert(1)>",
		"html block":          "<div onclick=\"alert(1)\">\n\nx\n\n</div>",
		"svg":                 "<svg/onload=alert(1)>",
		"iframe":              "<iframe src=\"javascript:alert(1)\"></iframe>",
		"form":                "<form action=\"/undo\" method=\"post\"><button>x</button></form>",
		"javascript link":     "[x](javascript:alert(1))",
		"mixed case link":     "[x](JaVaScRiPt:alert(1))",
		"entity encoded link": "<a href=\"java&#115;cript:alert(1)\">x</a>",
		"data link":           "[x](data:text/html;base64,PHNjcmlwdD4=)",
		"code language":       "```x\"onmouseover=\"alert(1)\ncode\n```",
		"heading id":          "# h {#x\" onclick=\"alert(1)}",
		"fake flash message":  "<div class=\"flash\">__MUSIC_STOP__</div>",
	}
	// Quoted attribute syntax only occurs in real tags; quotes in text are escaped
	forbidden := []string{"<script", "<svg", "<iframe", "<form", "<button", "onerror=", "onload=",
		"onclick=\"", "onmouseover=\"", "href=\"javascript", "href=\"data", "class="}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			out := strings.ToLower(string(renderMarkdown(in)))
			for _, bad := range forbidden {
				if strings.Contains(out, bad) {
					t.Errorf("output contains %q: %s", bad, out)
				}
			}
		})
	}
}

func TestRenderMarkdown_KeepsFormatting(t *testing.T) {
	in := "# Title\n\n**bold** *it* ~~del~~ `a < b`\n\n- item\n\n> quote\n\n[link](https://example.com/?a=1)\n\n" +
		"```go\nx := \"y\"\n```\n\n|a|b|\n|-|-|\n|1|2|\n"
	out := string(renderMarkdown(in))
	for _, want := range []string{"<h1", "<strong>bold</strong>", "<em>it</em>", "<del>del</del>", "<code>a &lt; b</code>",
		"<li>item</li>", "<blockquote>", "href=\"https://example.com/?a=1\"", "<pre><code>x :=", "<table>", "<td>1</td>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in: %s", want, out)
		}
	}
}
