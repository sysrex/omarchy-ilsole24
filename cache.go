package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"syscall"
	"time"
)

const (
	maxCache = 8 << 20
	maxSeen  = 256
)

type snapshot struct {
	Checked  time.Time `json:"checked"`
	Failures int       `json:"failures,omitempty"`
	Endpoint string    `json:"endpoint,omitempty"`
	Ready    bool      `json:"ready"`
	Items    []article `json:"items,omitempty"`
	Seen     []string  `json:"seen,omitempty"`
}

type cache map[string]snapshot

var errInvalidJSON = errors.New("invalid JSON")

func readJSON(path string, limit int64, dest any, strict bool) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > limit {
		return fmt.Errorf("%s: %w: exceeds %d bytes", path, errInvalidJSON, limit)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(dest); err != nil {
		return fmt.Errorf("%s: %w: %w", path, errInvalidJSON, err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("%s: %w: extra data after JSON", path, errInvalidJSON)
	}
	return nil
}

func loadCache(path string) (cache, error) {
	var saved cache
	if err := readJSON(path, maxCache, &saved, false); err != nil {
		return nil, err
	}
	if saved == nil {
		saved = make(cache)
	}
	return saved, nil
}

func saveCache(path string, saved cache) error {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(saved); err != nil {
		return err
	}
	if body.Len() > maxCache {
		return fmt.Errorf("cache exceeds %d bytes", maxCache)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".headlines-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := body.WriteTo(file)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s snapshot) due(now time.Time, interval time.Duration) bool {
	delay := interval << max(0, min(s.Failures, 3))
	return s.Checked.IsZero() || now.Before(s.Checked) || now.Sub(s.Checked) >= delay
}

func (s *snapshot) updateHomepage() (fresh []article) {
	previous := make(map[string]bool, len(s.Seen))
	for _, key := range s.Seen {
		previous[key] = true
	}
	keys := make([]string, 0, maxSeen)
	for _, item := range s.Items {
		key := articleKey(item.URL)
		keys = append(keys, key)
		if s.Ready && !previous[key] {
			fresh = append(fresh, item)
		}
	}
	for _, key := range s.Seen {
		if len(keys) == maxSeen {
			break
		}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	s.Seen = keys
	return fresh
}

func refresh(path string, cfg config, client *http.Client) (cache, []article, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, nil, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			saved, err := loadCache(path)
			return saved, nil, err
		}
		return nil, nil, err
	}
	saved, err := loadCache(path)
	if errors.Is(err, errInvalidJSON) {
		saved = make(cache)
	} else if err != nil {
		return nil, nil, err
	}

	type result struct {
		id    string
		items []article
		err   error
	}
	results := make(chan result, len(cfg.Feeds))
	pending := 0
	now := time.Now()
	interval := time.Duration(cfg.RefreshMinutes) * time.Minute
	for _, id := range cfg.Feeds {
		s := saved[id]
		endpoint := feedEndpoint(id)
		previousEndpoint := s.Endpoint
		if previousEndpoint == "" && s.Failures > 0 {
			// Legacy failures may have come from the original ID-based endpoint.
			previousEndpoint = rssBase + id + ".xml"
		}
		endpointChanged := previousEndpoint != "" && previousEndpoint != endpoint
		if endpointChanged {
			s.Failures = 0
		}
		if endpointChanged || s.due(now, interval) {
			s.Endpoint = endpoint
			saved[id] = s
			pending++
			go func() {
				items, err := fetchFeed(client, id)
				results <- result{id, items, err}
			}()
		}
	}
	if pending == 0 {
		return saved, nil, nil
	}

	var fresh []article
	var problems []error
	for range pending {
		result := <-results
		s := saved[result.id]
		s.Checked = time.Now()
		if result.err != nil {
			s.Failures = max(0, min(s.Failures, 2)) + 1
			problems = append(problems, fmt.Errorf("%s: %w", result.id, result.err))
		} else {
			s.Failures = 0
			s.Items = result.items
			if result.id == homepage {
				fresh = s.updateHomepage()
			}
			s.Ready = true
		}
		saved[result.id] = s
	}
	if err := saveCache(path, saved); err != nil {
		return saved, nil, errors.Join(errors.Join(problems...), err)
	}
	return saved, fresh, errors.Join(problems...)
}

type headline struct {
	article
	Feed string
}

func headlines(saved cache, ids []string) []headline {
	seen := make(map[string]bool)
	var items []headline
	for _, id := range ids {
		for _, item := range saved[id].Items {
			key := articleKey(item.URL)
			item.Title = plainText(item.Title, maxTitle)
			item.Summary = plainText(item.Summary, maxSummary)
			if key == "" || item.Title == "" || seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, headline{item, feedNames[id]})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Published.After(items[j].Published)
	})
	return items
}
