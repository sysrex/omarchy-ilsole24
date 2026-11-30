package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const usage = "Usage: sole-reader [pick | terminal | refresh | waybar]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sole-reader:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	mode := "pick"
	if len(args) == 1 {
		mode = args[0]
	}
	if len(args) > 1 {
		return errors.New(usage)
	}
	switch mode {
	case "-h", "--help", "help":
		fmt.Println(usage)
		return nil
	case "pick", "terminal", "refresh", "waybar":
	default:
		return errors.New(usage)
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	cfg, err := loadConfig(filepath.Join(configDir, "sole-reader", "config.json"))
	if err != nil {
		return err
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	path := filepath.Join(cacheDir, "sole-reader", "headlines.json")
	if mode == "waybar" {
		saved, err := loadCache(path)
		if err != nil {
			return err
		}
		return printWaybar(saved, cfg)
	}

	saved, fresh, refreshErr := refresh(path, cfg, newFeedClient())
	if cfg.NotifyHomepage && len(fresh) > 0 {
		if err := notify(cfg, fresh); err != nil {
			fmt.Fprintln(os.Stderr, "sole-reader:", err)
		}
	}
	if mode == "refresh" {
		return refreshErr
	}
	items := headlines(saved, cfg.Feeds)
	if len(items) == 0 {
		if refreshErr != nil {
			return refreshErr
		}
		fmt.Fprintln(os.Stderr, "sole-reader: no cached headlines available")
		return nil
	}
	if refreshErr != nil {
		fmt.Fprintln(os.Stderr, "sole-reader:", refreshErr)
	}
	item, err := pick(items, cfg.LauncherName, mode == "terminal")
	if err != nil || item == nil {
		return err
	}
	return launch(cfg, *item)
}

func pick(items []headline, name string, terminal bool) (*article, error) {
	// simplify: 80 rows keep Omarchy's single shell payload below Linux's argument limit.
	// Add feed filtering or paging if the picker needs to surface more cached headlines.
	items = items[:min(len(items), 80)]
	labels := make([]string, len(items))
	for i, item := range items {
		detail := item.Feed
		if !item.Published.IsZero() {
			detail += " · " + item.Published.Local().Format("02 Jan 15:04")
		}
		if item.Summary != "" {
			detail += " · " + item.Summary
		}
		labels[i] = fmt.Sprintf("%d. %s\t%s", i+1, item.Title, detail)
	}

	if !terminal && (os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "") {
		for _, menu := range []struct {
			name   string
			args   []string
			prefix string
			sep    string
			cancel int
		}{
			{"omarchy-menu-select", []string{name}, "\t", "\t", 1},
			{"walker", []string{"--dmenu", "--placeholder", name}, "", "  —  ", 130},
		} {
			if _, err := exec.LookPath(menu.name); err != nil {
				continue
			}
			rows := make([]string, len(labels))
			var input strings.Builder
			for i, label := range labels {
				rows[i] = strings.Replace(label, "\t", menu.sep, 1)
				fmt.Fprintln(&input, menu.prefix+rows[i])
			}
			cmd := exec.Command(menu.name, menu.args...)
			cmd.Stdin, cmd.Stderr = strings.NewReader(input.String()), os.Stderr
			out, err := cmd.Output()
			if failure, ok := err.(*exec.ExitError); ok && failure.ExitCode() == menu.cancel {
				return nil, nil
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "sole-reader: %s: %v\n", menu.name, err)
				continue
			}
			return matchSelection(items, rows, strings.TrimRight(string(out), "\r\n"))
		}
	}

	for _, label := range labels {
		fmt.Println(strings.Replace(label, "\t", "\n    ", 1))
	}
	fmt.Fprintf(os.Stderr, "%s — enter a number (blank to cancel): ", name)
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() {
		return nil, in.Err()
	}
	choice := strings.TrimSpace(in.Text())
	if choice == "" {
		return nil, nil
	}
	i, err := strconv.Atoi(choice)
	if err != nil || i < 1 || i > len(items) {
		return nil, fmt.Errorf("choose a number from 1 through %d", len(items))
	}
	return &items[i-1].article, nil
}

func matchSelection(items []headline, rows []string, choice string) (*article, error) {
	if choice == "" {
		return nil, nil
	}
	for i, row := range rows {
		if row == choice {
			return &items[i].article, nil
		}
	}
	return nil, errors.New("picker returned an unknown selection")
}

func launchArgs(cfg config, item article) ([]string, error) {
	if articleKey(item.URL) == "" {
		return nil, errors.New("invalid article URL")
	}
	args := []string{item.URL}
	if cfg.BrowserProfile != "" {
		args = append(args, "--profile-directory="+cfg.BrowserProfile)
	}
	if cfg.BrowserDataDir != "" {
		args = append(args, "--user-data-dir="+cfg.BrowserDataDir)
	}
	return args, nil
}

func launch(cfg config, item article) error {
	args, err := launchArgs(cfg, item)
	if err != nil {
		return err
	}
	cmd := exec.Command("omarchy-launch-webapp", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func notify(cfg config, fresh []article) error {
	latest := slices.MaxFunc(fresh, func(a, b article) int {
		return a.Published.Compare(b.Published)
	})
	summary := fmt.Sprintf("Homepage · %d new", len(fresh))
	if len(fresh) == 1 {
		summary += " headline"
	} else {
		summary += " headlines"
	}
	body := "Latest: " + html.EscapeString(latest.Title)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := exec.LookPath("omarchy-notification-send"); err == nil {
		args, err := launchArgs(cfg, latest)
		if err != nil {
			return err
		}
		params := []string{"--app-name", cfg.LauncherName, "-i", "text-x-generic", summary, body, "--exec", "omarchy-launch-webapp"}
		return exec.CommandContext(ctx, "omarchy-notification-send", append(params, args...)...).Run()
	}
	return exec.CommandContext(ctx, "notify-send", "-a", cfg.LauncherName, "-i", "text-x-generic", "--", summary, body).Run()
}

func printWaybar(saved cache, cfg config) error {
	items := headlines(saved, cfg.Feeds)
	label := "Sole"
	tooltip := html.EscapeString(cfg.LauncherName) + " · No cached headlines"
	if len(items) > 0 {
		label = fmt.Sprintf("%s · %d", label, len(items))
		tooltip = html.EscapeString(items[0].Title + " · " + items[0].Feed)
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"text": label, "tooltip": tooltip})
}
