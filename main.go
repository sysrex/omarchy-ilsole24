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
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const usage = "Usage: sole-reader [pick | terminal | refresh | waybar | json | open URL]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sole-reader:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	mode := "pick"
	if len(args) >= 1 {
		mode = args[0]
	}
	if len(args) > 1 && !(mode == "open" && len(args) == 2) {
		return errors.New(usage)
	}
	switch mode {
	case "-h", "--help", "help":
		fmt.Println(usage)
		return nil
	case "pick", "terminal", "refresh", "waybar", "json", "open":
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
	if mode == "open" {
		if len(args) != 2 {
			return errors.New(usage)
		}
		return launch(cfg, article{URL: args[1]}, 4*time.Second)
	}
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
	if mode == "json" {
		return printJSON(items, 10, refreshErr)
	}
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
	item, err := pick(items, cfg.LauncherName, mode == "terminal", 2*time.Minute)
	if err != nil || item == nil {
		return err
	}
	return launch(cfg, *item, 4*time.Second)
}

func pick(items []headline, name string, terminal bool, menuTimeout time.Duration) (*article, error) {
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
			{"omarchy-menu-select", []string{name, "--", "--width", "560", "--maxheight", "440"}, "\t", "\t", 1},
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
			signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			ctx, cancel := context.WithTimeout(signals, menuTimeout)
			cmd := exec.CommandContext(ctx, menu.name, menu.args...)
			cmd.Stdin = strings.NewReader(input.String())
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
			cmd.WaitDelay = time.Second
			out, err := cmd.Output()
			ctxErr := ctx.Err()
			cancel()
			stop()
			if ctxErr != nil {
				return nil, fmt.Errorf("%s: %w", menu.name, ctxErr)
			}
			if err != nil {
				failure, _ := err.(*exec.ExitError)
				if failure != nil && failure.ExitCode() == menu.cancel &&
					(menu.name != "omarchy-menu-select" || len(failure.Stderr) == 0) {
					return nil, nil
				}
				fmt.Fprintf(os.Stderr, "sole-reader: %s: %v\n", menu.name, err)
				if failure != nil {
					os.Stderr.Write(failure.Stderr)
				}
				continue
			}
			return matchSelection(items, rows, strings.TrimRight(string(out), "\r\n"))
		}
	}

	interactive := terminal || stdinIsTerminal()
	if interactive {
		for _, label := range labels {
			fmt.Println(strings.Replace(label, "\t", "\n    ", 1))
		}
		fmt.Fprintf(os.Stderr, "%s — enter a number (blank to cancel): ", name)
	}
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() {
		if err := in.Err(); err != nil || interactive {
			return nil, err
		}
		return nil, errors.New("no usable stdin for terminal picker; run sole-reader terminal in a terminal")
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

func stdinIsTerminal() bool {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), syscall.TCGETS, uintptr(unsafe.Pointer(&termios)))
	return errno == 0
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

func launch(cfg config, item article, grace time.Duration) error {
	args, err := launchArgs(cfg, item)
	if err != nil {
		return err
	}
	cmd := exec.Command("omarchy-launch-webapp", args...)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err = <-done:
	case <-timer.C:
	}
	if err != nil {
		return fmt.Errorf("omarchy-launch-webapp: %w", err)
	}
	return nil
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

// printJSON writes the newest headlines for the bar panel. A refresh error is
// reported alongside any cached headlines so the panel can still show them.
func printJSON(items []headline, limit int, refreshErr error) error {
	type row struct {
		Title     string `json:"title"`
		URL       string `json:"url"`
		Feed      string `json:"feed"`
		Summary   string `json:"summary"`
		Published string `json:"published"`
	}
	out := struct {
		Items []row  `json:"items"`
		Error string `json:"error,omitempty"`
	}{Items: []row{}}
	for _, item := range items[:min(len(items), limit)] {
		r := row{Title: item.Title, URL: item.URL, Feed: item.Feed, Summary: item.Summary}
		if !item.Published.IsZero() {
			r.Published = item.Published.Local().Format("02 Jan 15:04")
		}
		out.Items = append(out.Items, r)
	}
	if refreshErr != nil {
		out.Error = refreshErr.Error()
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}
