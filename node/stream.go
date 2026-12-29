package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const epicLoginLogScript = `f=$(ls -t /home/retro/.local/share/com.epicgames.eglv2/logs/EpicGamesLauncher_*.log 2>/dev/null | head -n 1); [ -n "$f" ] || exit 0; grep -h -E "BrowserOpenFailed|AwaitingCallback" "$f" 2>/dev/null | tail -n 60`

var (
	wolfAppContainerPrefixes = []string{"WolfSteam_", "WolfLutris_", "WolfHeroic_", "WolfEpic_"}
	epicOpenURLRE            = regexp.MustCompile(`"xdg-open" "([^"]+)"`)
	epicAwaitPortRE          = regexp.MustCompile(`AwaitingCallback port=([0-9]+)`)
)

var (
	errEpicNoLink      = errors.New("No Epic sign-in link found. Start Epic Games in Wolf and press Sign in first.")
	errEpicInvalidLink = errors.New("Epic sign-in link is invalid. Press Sign in in Epic Games and try again.")
	errEpicStale       = errors.New("Epic sign-in link expired or was replaced. Press Sign in in Epic Games and try again.")
	errEpicNoContainer = errors.New("Epic Games is not running in Wolf. Start the Epic Games app first.")
)

type epicLoginAttempt struct {
	URL   string
	Port  string
	State string
}

func isWolfAppContainer(name string) bool {
	for _, prefix := range wolfAppContainerPrefixes {
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			return true
		}
	}
	return false
}

func (n *Node) wolfAppContainers(ctx context.Context, all bool) ([]string, error) {
	args := []string{"ps"}
	if all {
		args = append(args, "-a")
	}
	args = append(args, "--format", "{{.Names}}")
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "docker", args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker ps failed: %w", err)
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(line)
		if isWolfAppContainer(name) {
			names = append(names, name)
		}
	}
	return names, nil
}

func (n *Node) wolfEpicContainer(ctx context.Context) (string, error) {
	names, err := n.wolfAppContainers(ctx, false)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if strings.HasPrefix(name, "WolfEpic_") {
			return name, nil
		}
	}
	return "", errEpicNoContainer
}

func (n *Node) killWolfApps(ctx context.Context) (string, error) {
	names, err := n.wolfAppContainers(ctx, true)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "No Wolf app containers to remove", nil
	}
	args := append([]string{"rm", "-f"}, names...)
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "docker", args...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), fmt.Errorf("could not remove Wolf app containers: %w", err)
	}
	return fmt.Sprintf("Removed %d Wolf app container(s)", len(names)), nil
}

func parseEpicLoginAttempt(output string) (*epicLoginAttempt, error) {
	lines := strings.Split(output, "\n")
	rawURL := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if !strings.Contains(lines[i], "BrowserOpenFailed") {
			continue
		}
		if match := epicOpenURLRE.FindStringSubmatch(lines[i]); match != nil {
			rawURL = match[1]
			break
		}
	}
	if rawURL == "" {
		return nil, errEpicNoLink
	}
	authURL, err := url.Parse(rawURL)
	if err != nil || authURL.Scheme != "https" || !strings.EqualFold(authURL.Host, "www.epicgames.com") || authURL.Path != "/id/login" {
		return nil, errEpicInvalidLink
	}
	query := authURL.Query()
	state := query.Get("state")
	if state == "" || query.Get("client_id") == "" || query.Get("code_challenge") == "" || query.Get("response_type") != "code" {
		return nil, errEpicInvalidLink
	}
	redirect, err := url.Parse(query.Get("redirect_uri"))
	if err != nil || redirect.Scheme != "http" || redirect.User != nil || redirect.Hostname() != "127.0.0.1" || redirect.Path != "/launcher/authorized" {
		return nil, errEpicInvalidLink
	}
	port := redirect.Port()
	if port == "" {
		return nil, errEpicInvalidLink
	}
	awaitPort := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if !strings.Contains(lines[i], "AwaitingCallback") {
			continue
		}
		if match := epicAwaitPortRE.FindStringSubmatch(lines[i]); match != nil {
			awaitPort = match[1]
			break
		}
	}
	if awaitPort == "" || awaitPort != port {
		return nil, errEpicStale
	}
	return &epicLoginAttempt{URL: rawURL, Port: port, State: state}, nil
}

func buildEpicCallbackURL(raw string, attempt *epicLoginAttempt) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return "", errors.New("callback URL is required")
	}
	callback, err := url.Parse(raw)
	if err != nil || callback.Scheme != "http" || callback.User != nil || callback.Hostname() != "127.0.0.1" || callback.Path != "/launcher/authorized" {
		return "", errors.New("callback URL must start with http://127.0.0.1:<port>/launcher/authorized")
	}
	port := callback.Port()
	if port == "" {
		return "", errors.New("callback URL has no port")
	}
	query := callback.Query()
	if query.Get("code") == "" || query.Get("state") == "" {
		return "", errors.New("callback URL must contain code and state")
	}
	if attempt == nil || attempt.Port != port || attempt.State != query.Get("state") {
		return "", errEpicStale
	}
	return "http://127.0.0.1:" + attempt.Port + "/launcher/authorized?" + callback.RawQuery, nil
}

func dockerExecOutput(ctx context.Context, timeout time.Duration, container string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"exec", container}, args...)
	out, err := exec.CommandContext(cctx, "docker", full...).CombinedOutput()
	return string(out), err
}

func (n *Node) epicLoginAttempt(ctx context.Context, container string) (*epicLoginAttempt, error) {
	out, err := dockerExecOutput(ctx, 8*time.Second, container, "sh", "-c", epicLoginLogScript)
	if err != nil {
		return nil, errors.New("could not read the Epic Games log")
	}
	return parseEpicLoginAttempt(out)
}

func (n *Node) epicLoginLink(ctx context.Context) (string, error) {
	container, err := n.wolfEpicContainer(ctx)
	if err != nil {
		return "", err
	}
	attempt, err := n.epicLoginAttempt(ctx, container)
	if err != nil {
		return "", err
	}
	return attempt.URL, nil
}

func (n *Node) completeEpicLogin(ctx context.Context, callbackURL string) (string, error) {
	container, err := n.wolfEpicContainer(ctx)
	if err != nil {
		return "", err
	}
	attempt, err := n.epicLoginAttempt(ctx, container)
	if err != nil {
		return "", err
	}
	callback, err := buildEpicCallbackURL(callbackURL, attempt)
	if err != nil {
		return "", err
	}
	out, err := dockerExecOutput(ctx, 15*time.Second, container,
		"curl", "--noproxy", "*", "--silent", "--show-error", "--max-time", "10",
		"--output", "/dev/null", "--write-out", "%{http_code}", callback)
	if err != nil {
		return "", errors.New("could not deliver the Epic callback. Press Sign in again and retry.")
	}
	status, convErr := strconv.Atoi(strings.TrimSpace(out))
	if convErr != nil || status < 200 || status >= 400 {
		code := strings.TrimSpace(out)
		if code == "" {
			code = "unknown"
		}
		return "", fmt.Errorf("Epic rejected the callback (HTTP %s). Press Sign in again and retry.", code)
	}
	return "Epic login completed", nil
}
