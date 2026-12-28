package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(Files, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFilesHasContractEntries(t *testing.T) {
	entries, err := fs.ReadDir(Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if want := "index.html not-found.html static"; strings.Join(got, " ") != want {
		t.Errorf("entries = %v, want %s", got, want)
	}
}

// The Content-Security-Policy blocks all of these.
func TestPagesHaveNoInlineCode(t *testing.T) {
	inline := map[string]*regexp.Regexp{
		"style element":   regexp.MustCompile(`(?i)<style\b`),
		"style attribute": regexp.MustCompile(`(?i)<[^>]*\sstyle\s*=`),
		"event handler":   regexp.MustCompile(`(?i)<[^>]*\son[a-z]+\s*=`),
		"javascript: URL": regexp.MustCompile(`(?i)javascript:`),
	}
	script := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	for _, page := range []string{"index.html", "not-found.html"} {
		html := read(t, page)
		for name, re := range inline {
			if m := re.FindString(html); m != "" {
				t.Errorf("%s has an inline %s: %s", page, name, m)
			}
		}
		for _, m := range script.FindAllStringSubmatch(html, -1) {
			if !strings.Contains(m[1], "src=") || strings.TrimSpace(m[2]) != "" {
				t.Errorf("%s has an inline script: %s", page, m[0])
			}
		}
	}
}

func TestPageReferencesAreAbsoluteAndExist(t *testing.T) {
	ref := regexp.MustCompile(`(?:src|href)="([^"]*)"`)
	for _, page := range []string{"index.html", "not-found.html"} {
		for _, m := range ref.FindAllStringSubmatch(read(t, page), -1) {
			if m[1] == "/" {
				continue
			}
			if !strings.HasPrefix(m[1], "/static/") {
				t.Errorf("%s refers to %q, want a path under /static/", page, m[1])
				continue
			}
			read(t, strings.TrimPrefix(m[1], "/"))
		}
	}
}

func TestNotFoundPageWorksWithoutJavaScript(t *testing.T) {
	html := read(t, "not-found.html")
	if strings.Contains(html, "<script") {
		t.Error("not-found.html uses a script")
	}
	if !strings.Contains(html, `href="/"`) {
		t.Error("not-found.html does not link to /")
	}
}
