package main

import (
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	origin     = "https://www.ilsole24ore.com"
	rssBase    = origin + "/rss/"
	homepage   = "primapagina"
	maxFeed    = 1 << 20
	maxItems   = 64
	maxTitle   = 180
	maxSummary = 200
)

var feedNames = map[string]string{
	homepage: "Homepage", "italia": "Italia", "economia": "Economia",
	"finanza": "Finanza", "norme-e-tributi": "Norme e Tributi",
	"mondo": "Mondo", "tecnologia": "Tecnologia", "finanza-personale": "Finanza Personale",
	"management": "Management", "cultura": "Cultura", "salute": "Salute",
	"viaggi": "Viaggi", "food": "Food", "moda": "Moda", "motori": "Motori",
	"casa": "Real Estate", "sport24": "Sport24", "commenti": "Commenti",
	"radiocor": "Radiocor",
}

type config struct {
	Feeds          []string `json:"feeds"`
	RefreshMinutes int      `json:"refresh_minutes"`
	NotifyHomepage bool     `json:"notify_homepage"`
	LauncherName   string   `json:"launcher_name"`
	BrowserProfile string   `json:"browser_profile"`
	BrowserDataDir string   `json:"browser_data_dir"`
}

func loadConfig(path string) (config, error) {
	cfg := config{
		Feeds:          []string{homepage, "italia", "economia", "finanza", "norme-e-tributi"},
		RefreshMinutes: 30,
		LauncherName:   "Sole Reader",
	}
	if err := readJSON(path, 16<<10, &cfg, true); err != nil {
		return cfg, err
	}
	if len(cfg.Feeds) == 0 || cfg.RefreshMinutes < 30 || cfg.RefreshMinutes > 1440 {
		return cfg, fmt.Errorf("choose at least one feed and refresh_minutes between 30 and 1440")
	}
	seen := make(map[string]bool)
	for _, id := range cfg.Feeds {
		if feedNames[id] == "" || seen[id] {
			return cfg, fmt.Errorf("unknown or repeated feed %q", id)
		}
		seen[id] = true
	}
	if cfg.NotifyHomepage && !seen[homepage] {
		return cfg, fmt.Errorf("notify_homepage requires the %s feed", homepage)
	}
	cfg.LauncherName = plainText(cfg.LauncherName, 80)
	if cfg.LauncherName == "" {
		return cfg, fmt.Errorf("launcher_name must contain text")
	}
	if strings.ContainsAny(cfg.BrowserProfile, "/\\\x00\n\r") || cfg.BrowserProfile == "." || cfg.BrowserProfile == ".." {
		return cfg, fmt.Errorf("browser_profile must be a Chromium profile directory name")
	}
	if cfg.BrowserDataDir != "" && (!filepath.IsAbs(cfg.BrowserDataDir) || strings.ContainsAny(cfg.BrowserDataDir, "\x00\n\r")) {
		return cfg, fmt.Errorf("browser_data_dir must be an absolute path")
	}
	return cfg, nil
}

type article struct {
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Published time.Time `json:"published"`
	Summary   string    `json:"summary,omitempty"`
}

func articleKey(raw string) string {
	if len(raw) > 2048 || !strings.HasPrefix(raw, origin+"/art/") ||
		strings.ContainsAny(raw, "\\#") || strings.ContainsFunc(raw, unsafeRune) {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	slug := strings.TrimPrefix(u.Path, "/art/")
	if !utf8.ValidString(slug) || slug == "" || slug == "." || slug == ".." ||
		strings.ContainsAny(slug, "/\\%?#") || strings.ContainsFunc(slug, unsafeRune) {
		return ""
	}
	return slug
}

func unsafeRune(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
}

func plainText(s string, limit int) string {
	s = strings.Join(strings.FieldsFunc(s, unsafeRune), " ")
	if len(s) <= limit {
		return s
	}
	cut := limit - len("…")
	for !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]) + "…"
}

var tags = regexp.MustCompile(`<[^<>]*>`)

func newFeedClient() *http.Client {
	return &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func feedEndpoint(id string) string {
	if id == homepage {
		return rssBase + "homepage.xml"
	}
	return rssBase + id + ".xml"
}

func fetchFeed(client *http.Client, id string) ([]article, error) {
	if feedNames[id] == "" {
		return nil, fmt.Errorf("unknown feed %q", id)
	}
	req, err := http.NewRequest(http.MethodGet, feedEndpoint(id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SoleReader/1.0")
	req.Header.Set("Accept", "application/rss+xml, text/xml, application/xml")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, fmt.Errorf("HTTP %d: RSS redirects are disabled", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxFeed {
		return nil, fmt.Errorf("RSS exceeds %d bytes", maxFeed)
	}
	return parseRSS(body)
}

func parseRSS(body []byte) ([]article, error) {
	var rss struct {
		XMLName xml.Name `xml:"rss"`
		Channel *struct {
			Items []struct {
				Title   string `xml:"title"`
				Link    string `xml:"link"`
				Date    string `xml:"pubDate"`
				Summary string `xml:"description"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, err
	}
	if rss.Channel == nil {
		return nil, fmt.Errorf("RSS channel missing")
	}
	var items []article
	seen := make(map[string]bool)
	for _, item := range rss.Channel.Items {
		link := strings.TrimSpace(item.Link)
		key := articleKey(link)
		title := plainText(html.UnescapeString(item.Title), maxTitle)
		if key == "" || title == "" || seen[key] {
			continue
		}
		seen[key] = true
		published, _ := mail.ParseDate(strings.TrimSpace(item.Date))
		summary := plainText(html.UnescapeString(tags.ReplaceAllString(item.Summary, " ")), maxSummary)
		items = append(items, article{title, link, published, summary})
		if len(items) == maxItems {
			break
		}
	}
	if len(rss.Channel.Items) > 0 && len(items) == 0 {
		return nil, fmt.Errorf("RSS contains no usable article metadata")
	}
	return items, nil
}
