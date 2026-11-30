package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func feedXML(slug string) string {
	return fmt.Sprintf(`<rss version="2.0"><channel><item>
		<title>Titolo &amp; mercato</title>
		<link>%s/art/%s</link>
		<pubDate>Mon, 30 Nov 2026 08:59:00 GMT</pubDate>
		<description><![CDATA[<p>Sintesi &amp; dati</p>]]></description>
	</item></channel></rss>`, origin, slug)
}

func TestFeedBoundary(t *testing.T) {
	client := newFeedClient()
	for _, target := range []string{
		"https://example.com/rss/primapagina.xml",
		"http://www.ilsole24ore.com/rss/primapagina.xml",
		origin + "/art/story",
		"/rss/italia.xml",
		"/rss/primapagina.xml?other",
		"/rss/primapagina.xml",
		"/rss/homepage.xml",
	} {
		requests := 0
		client.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
			requests++
			if got := req.URL.String(); got != origin+"/rss/homepage.xml" || req.Method != http.MethodGet || req.Header.Get("User-Agent") == "" {
				t.Fatalf("unexpected feed request: %s %s", req.Method, got)
			}
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {target}},
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		})
		if _, err := fetchFeed(client, homepage); err == nil || requests != 1 {
			t.Fatalf("redirect to %s: requests=%d err=%v", target, requests, err)
		}
		if _, err := fetchFeed(client, "../art/story"); err == nil || requests != 1 {
			t.Fatalf("arbitrary ID: requests=%d err=%v", requests, err)
		}
	}
	client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(strings.Repeat(" ", maxFeed+1))),
		}, nil
	})
	if _, err := fetchFeed(client, homepage); err == nil {
		t.Fatal("accepted oversized feed")
	}
}

func TestArticleMetadataAndSelection(t *testing.T) {
	for _, link := range []string{
		"https://www.ilsole24ore.com.evil.example/art/story",
		"https://www.ilsole24ore.com@evil.example/art/story",
		"https://www.ilsole24ore.com:443/art/story",
		"http://www.ilsole24ore.com/art/story",
		origin + "/rss/primapagina.xml",
		origin + "/art/",
		origin + "/art/..",
		origin + "/art/%2e%2e",
		origin + "/art/%2fstory",
		origin + "/art/%252e",
		origin + "/art/%5cstory",
		origin + "/art/%00",
		origin + "/art/story#fragment",
		origin + "/art/story\n",
	} {
		if key := articleKey(link); key != "" {
			t.Errorf("accepted %q as %q", link, key)
		}
	}
	items, err := parseRSS([]byte(feedXML("storia?source=rss")))
	if err != nil || len(items) != 1 {
		t.Fatalf("parseRSS: %v, %v", items, err)
	}
	item := items[0]
	if item.Title != "Titolo & mercato" || item.Summary != "Sintesi & dati" ||
		!item.Published.Equal(time.Date(2026, 11, 30, 8, 59, 0, 0, time.UTC)) ||
		articleKey(item.URL) != "storia" {
		t.Fatalf("unexpected metadata: %+v", item)
	}
	if _, err := parseRSS([]byte("<rss/>")); err == nil {
		t.Fatal("accepted RSS without a channel")
	}
	if got, err := parseRSS([]byte("<rss><channel/></rss>")); err != nil || len(got) != 0 {
		t.Fatalf("empty feed: %v, %v", got, err)
	}
	cfg := config{BrowserProfile: "Profile 1", BrowserDataDir: "/home/user/Browser Data"}
	rows := []string{"1. Titolo & mercato\tHomepage"}
	headlines := []headline{{item, "Homepage"}}
	selected, err := matchSelection(headlines, rows, rows[0])
	if err != nil || selected == nil || selected.URL != item.URL {
		t.Fatalf("matched row: %v, %v", selected, err)
	}
	if _, err := matchSelection(headlines, rows, origin+"/art/another"); err == nil {
		t.Fatal("accepted an unmatched URL from picker")
	}
	args, err := launchArgs(cfg, *selected)
	if err != nil || strings.Join(args, "|") != item.URL+"|--profile-directory=Profile 1|--user-data-dir=/home/user/Browser Data" {
		t.Fatalf("launch arguments: %q, %v", args, err)
	}
}

func TestRefreshBackoffAndHomepage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "headlines.json")
	cfg := config{Feeds: []string{homepage}, RefreshMinutes: 30}
	client := newFeedClient()
	requests, status, body := 0, http.StatusOK, feedXML("first")
	client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	run := func(wantErr bool, wantRequests, wantFresh int) cache {
		t.Helper()
		saved, fresh, err := refresh(path, cfg, client)
		if (err != nil) != wantErr || requests != wantRequests || len(fresh) != wantFresh {
			t.Fatalf("refresh: requests=%d, fresh=%v, err=%v", requests, fresh, err)
		}
		return saved
	}
	age := func(saved cache, by time.Duration) {
		t.Helper()
		s := saved[homepage]
		s.Checked = time.Now().Add(-by)
		saved[homepage] = s
		if err := saveCache(path, saved); err != nil {
			t.Fatal(err)
		}
	}

	saved := run(false, 1, 0)
	run(false, 1, 0)
	age(saved, 31*time.Minute)
	status = http.StatusServiceUnavailable
	saved = run(true, 2, 0)
	if got := saved[homepage]; len(got.Items) != 1 || got.Items[0].URL != origin+"/art/first" || got.Failures != 1 {
		t.Fatalf("failure discarded cache or backoff: %+v", got)
	}
	age(saved, 31*time.Minute)
	run(false, 2, 0)
	age(saved, 61*time.Minute)
	status, body = http.StatusOK, feedXML("second")
	saved = run(false, 3, 1)
	if saved[homepage].Failures != 0 {
		t.Fatal("success did not reset backoff")
	}
	age(saved, 31*time.Minute)
	body = feedXML("first?source=homepage")
	run(false, 4, 0)
}

func TestPickerDelegatesOnlyMatchedRow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", "test")
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	logPath := filepath.Join(dir, "launch.log")
	t.Setenv("LAUNCH_LOG", logPath)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("omarchy-menu-select", `#!/bin/sh
[ "$*" = 'Sole Reader -- --width 560 --maxheight 440' ] || exit 2
IFS= read -r row
printf '%s\n' "${row#?}"
`)
	write("walker", "#!/bin/sh\nexit 99")
	write("omarchy-launch-webapp", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$LAUNCH_LOG\"")
	if err := os.Mkdir(filepath.Join(dir, "sole-reader"), 0700); err != nil {
		t.Fatal(err)
	}
	write("sole-reader/config.json", `{"feeds":["primapagina"],"browser_profile":"Profile 1","browser_data_dir":"/home/user/Browser Data"}`)
	path := filepath.Join(dir, "sole-reader", "headlines.json")
	item := article{Title: "Headline", URL: origin + "/art/story"}
	if err := saveCache(path, cache{homepage: {Checked: time.Now(), Ready: true, Items: []article{item}}}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"pick"}); err != nil {
		t.Fatal(err)
	}
	checkLaunch := func() {
		t.Helper()
		log, err := os.ReadFile(logPath)
		if err != nil || string(log) != item.URL+"\n--profile-directory=Profile 1\n--user-data-dir=/home/user/Browser Data\n" {
			t.Fatalf("launcher received %q, err=%v", log, err)
		}
	}
	checkLaunch()
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	stderr := captureDesktopStderr(t)
	write("omarchy-menu-select", "#!/bin/sh\necho 'mktemp: failed to create file' >&2\nexit 1")
	write("walker", "#!/bin/sh\nIFS= read -r row\nprintf '%s\\n' \"$row\"")
	if err := run(nil); err != nil {
		t.Fatalf("Walker fallback: %v", err)
	}
	checkLaunch()
	diagnostics, err := os.ReadFile(stderr)
	if err != nil || !strings.Contains(string(diagnostics), "mktemp: failed to create file") {
		t.Fatalf("missing picker diagnostics: %q, %v", diagnostics, err)
	}
	if err := os.Remove(filepath.Join(dir, "omarchy-launch-webapp")); err != nil {
		t.Fatal(err)
	}
	write("walker", "#!/bin/sh\nexit 99")
	write("omarchy-menu-select", "#!/bin/sh\nexit 1")
	if err := run(nil); err != nil {
		t.Fatalf("cancel tried a fallback or launched: %v", err)
	}
	write("omarchy-menu-select", "#!/bin/sh\nprintf '%s\\n' 'https://www.ilsole24ore.com/art/forged'")
	if err := run(nil); err == nil || !strings.Contains(err.Error(), "unknown selection") {
		t.Fatalf("invalid menu output: %v", err)
	}
}

func captureDesktopStderr(t *testing.T) string {
	t.Helper()
	log, err := os.CreateTemp(t.TempDir(), "stderr-")
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = log
	t.Cleanup(func() {
		os.Stderr = original
		log.Close()
	})
	return log.Name()
}

func TestLaunchReportsEarlyFailureAndReturnsWhileRunning(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stderr := captureDesktopStderr(t)
	item := article{URL: origin + "/art/story"}
	script := filepath.Join(dir, "omarchy-launch-webapp")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'Chrome startup failed' >&2\nexit 23\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var failure *exec.ExitError
	if err := launch(config{}, item, time.Second); !errors.As(err, &failure) || failure.ExitCode() != 23 {
		t.Fatalf("launcher failure: %v", err)
	}
	log, err := os.ReadFile(stderr)
	if err != nil || !strings.Contains(string(log), "Chrome startup failed") {
		t.Fatalf("missing launcher diagnostics: %q, %v", log, err)
	}

	t.Setenv("LAUNCH_RELEASE", filepath.Join(dir, "release"))
	if err := os.WriteFile(script, []byte(`#!/bin/sh
echo 'Chrome startup in progress' >&2
while [ -d "${LAUNCH_RELEASE%/*}" ] && [ ! -e "$LAUNCH_RELEASE" ]; do /bin/sleep 0.01; done
`), 0700); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- launch(config{}, item, 100*time.Millisecond) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("launch waited for the browser to exit")
	}
	log, err = os.ReadFile(stderr)
	if err != nil || !strings.Contains(string(log), "Chrome startup in progress") {
		t.Fatalf("missing diagnostics at end of grace period: %q, %v", log, err)
	}
}

func TestPickerTerminalFallback(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	items := []headline{{article{Title: "Headline", URL: origin + "/art/story"}, "Homepage"}}
	original := os.Stdin
	t.Cleanup(func() { os.Stdin = original })
	stderr := captureDesktopStderr(t)
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = in
	if _, err := pick(items, "Sole Reader", false, time.Second); err == nil || !strings.Contains(err.Error(), "no usable stdin") {
		t.Fatalf("pick with /dev/null: %v", err)
	}
	in.Close()
	if _, err := pick(items, "Sole Reader", false, time.Second); err == nil {
		t.Fatal("pick accepted a closed stdin descriptor")
	}
	if diagnostics, err := os.ReadFile(stderr); err != nil || len(diagnostics) != 0 {
		t.Fatalf("unusable stdin displayed a terminal prompt: %q, %v", diagnostics, err)
	}
	for _, tc := range []struct {
		name, input string
		terminal    bool
		wantItem    bool
		wantError   bool
	}{
		{name: "closed pipe", wantError: true},
		{name: "piped choice", input: "1\n", wantItem: true},
		{name: "piped cancel", input: "\n"},
		{name: "explicit terminal at EOF", terminal: true},
		{name: "explicit terminal choice", input: "1\n", terminal: true, wantItem: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			_, err = io.WriteString(writer, tc.input)
			writer.Close()
			if err != nil {
				t.Fatal(err)
			}
			os.Stdin = in
			got, err := pick(items, "Sole Reader", tc.terminal, time.Second)
			if (err != nil) != tc.wantError || (got != nil) != tc.wantItem {
				t.Fatalf("pick returned %v, %v", got, err)
			}
		})
	}
}

func TestPickerTimesOutNativeHelper(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", "test")
	stopped := filepath.Join(dir, "stopped")
	t.Setenv("PICKER_STOPPED", stopped)
	script := `#!/bin/sh
trap ': > "$PICKER_STOPPED"; exit 1' TERM
while :; do /bin/sleep 1; done
`
	if err := os.WriteFile(filepath.Join(dir, "omarchy-menu-select"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	items := []headline{{article{Title: "Headline", URL: origin + "/art/story"}, "Homepage"}}
	_, err := pick(items, "Sole Reader", false, 100*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected picker timeout, got %v", err)
	}
	if _, err := os.Stat(stopped); err != nil {
		t.Fatalf("native helper missed cancellation: %v", err)
	}
}
