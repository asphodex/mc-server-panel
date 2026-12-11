package websearch

import (
	"context"
	"strings"
	"testing"
)

func TestFetchRefusesPrivateTargets(t *testing.T) {
	for _, u := range []string{
		"http://localhost:8080/api/servers",
		"http://127.0.0.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/",
		"file:///etc/passwd",
	} {
		if _, err := Fetch(context.Background(), u); err == nil {
			t.Errorf("Fetch(%q) was allowed; it must be refused", u)
		}
	}
}

func TestStripHTML(t *testing.T) {
	got := stripHTML(`<html><head><style>a{}</style></head><body><h1>Title</h1>
<p>Hello &amp; welcome</p><script>evil()</script><ul><li>one</li><li>two</li></ul></body></html>`)
	for _, want := range []string{"Title", "Hello & welcome", "one", "two"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{"evil()", "a{}", "<p>"} {
		if strings.Contains(got, bad) {
			t.Errorf("unexpected %q in:\n%s", bad, got)
		}
	}
}

func TestDDGURLUnwrapsRedirect(t *testing.T) {
	got := ddgURL("//duckduckgo.com/l/?uddg=https%3A%2F%2Fdocs.neoforged.net%2Fitems&amp;rut=x")
	if got != "https://docs.neoforged.net/items" {
		t.Errorf("got %q", got)
	}
}
