package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRefreshRetriesChangedHomepageEndpointOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "headlines.json")
	cfg := config{Feeds: []string{homepage, "italia"}, RefreshMinutes: 30}
	old := article{Title: "Old headline", URL: origin + "/art/old"}
	seen := []string{"old", "previously-seen"}
	if err := saveCache(path, cache{
		homepage: {Checked: time.Now(), Failures: 3, Ready: true, Items: []article{old}, Seen: seen},
		"italia": {Checked: time.Now(), Ready: true},
	}); err != nil {
		t.Fatal(err)
	}
	requests := 0
	status := http.StatusServiceUnavailable
	body := strings.Replace(feedXML("previously-seen"), "</channel>",
		`<item><title>New headline</title><link>`+origin+`/art/new</link></item></channel>`, 1)
	client := newFeedClient()
	client.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if got := req.URL.String(); got != origin+"/rss/homepage.xml" {
			t.Errorf("unexpected endpoint %s", got)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	saved, fresh, err := refresh(path, cfg, client)
	if err == nil || requests != 1 || len(fresh) != 0 {
		t.Fatalf("first canonical attempt: requests=%d, fresh=%v, err=%v", requests, fresh, err)
	}
	s := saved[homepage]
	if s.Endpoint != origin+"/rss/homepage.xml" || s.Failures != 1 || !s.Ready ||
		!slices.Equal(s.Items, []article{old}) || !slices.Equal(s.Seen, seen) {
		t.Fatalf("expected current endpoint, fresh backoff, and intact baseline: %+v", s)
	}
	if _, _, err := refresh(path, cfg, client); err != nil || requests != 1 {
		t.Fatalf("backoff after migration: requests=%d, err=%v", requests, err)
	}

	s.Checked = time.Now().Add(-61 * time.Minute)
	saved[homepage] = s
	if err := saveCache(path, saved); err != nil {
		t.Fatal(err)
	}
	status = http.StatusOK
	saved, fresh, err = refresh(path, cfg, client)
	if err != nil || requests != 2 || len(fresh) != 1 || fresh[0].URL != origin+"/art/new" ||
		saved[homepage].Failures != 0 {
		t.Fatalf("canonical recovery: requests=%d, fresh=%v, err=%v", requests, fresh, err)
	}
}

func TestRefreshKeepsFreshUnversionedHomepage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "headlines.json")
	if err := saveCache(path, cache{homepage: {Checked: time.Now(), Ready: true}}); err != nil {
		t.Fatal(err)
	}
	cfg := config{Feeds: []string{homepage}, RefreshMinutes: 30}
	client := newFeedClient()
	client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected request for fresh snapshot")
	})
	if _, _, err := refresh(path, cfg, client); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshRecoversInvalidCache(t *testing.T) {
	for name, body := range map[string]string{
		"truncated":     `{"primapagina":`,
		"trailing data": `{"primapagina":{"ready":true,"seen":["old"]}} {}`,
		"oversized":     strings.Repeat(" ", maxCache+1),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "headlines.json")
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
				t.Fatal(err)
			}

			cfg := config{Feeds: []string{homepage}, RefreshMinutes: 30}
			requests := 0
			client := newFeedClient()
			client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(feedXML("first")))}, nil
			})
			if _, _, err := refresh(path, cfg, client); !errors.Is(err, errInvalidJSON) || requests != 0 {
				t.Fatalf("refresh without lock: requests=%d, err=%v", requests, err)
			}
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
				t.Fatal(err)
			}

			if _, fresh, err := refresh(path, cfg, client); err != nil || requests != 1 || len(fresh) != 0 {
				t.Fatalf("recover cache: requests=%d, fresh=%v, err=%v", requests, fresh, err)
			}
			saved, err := loadCache(path)
			s := saved[homepage]
			if err != nil || !s.Ready || !slices.Equal(s.Seen, []string{"first"}) || len(s.Items) != 1 {
				t.Fatalf("rebuilt cache: %+v, err=%v", s, err)
			}
		})
	}
}

func TestRefreshPreservesCacheReadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "headlines.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := config{Feeds: []string{homepage}, RefreshMinutes: 30}
	client := newFeedClient()
	client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Error("refresh fetched a feed after a cache read error")
		return nil, errors.New("unexpected request")
	})
	if _, _, err := refresh(path, cfg, client); !errors.Is(err, syscall.EISDIR) {
		t.Fatalf("expected directory read error, got %v", err)
	}
}
