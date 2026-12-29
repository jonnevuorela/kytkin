package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"kytkin/protocol"
)

type updateChecker struct {
	mu       sync.Mutex
	repo     string
	apiURL   string
	interval time.Duration
	client   *http.Client

	latestVersion string
	releaseURL    string
	checkedAt     time.Time
	lastErr       string
	attemptedAt   time.Time
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
}

func newUpdateChecker(cfg config) *updateChecker {
	return &updateChecker{
		repo:     cfg.UpdateRepo,
		apiURL:   cfg.UpdateAPIURL,
		interval: cfg.UpdateInterval,
		client:   &http.Client{Timeout: 8 * time.Second},
	}
}

func (u *updateChecker) endpoint() string {
	if u.apiURL != "" {
		return u.apiURL
	}
	return "https://api.github.com/repos/" + u.repo + "/releases/latest"
}

func (u *updateChecker) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.endpoint(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "kytkin-hub")
	resp, err := u.client.Do(req)
	if err != nil {
		u.setError(err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
		u.setError(err)
		return err
	}
	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		err = fmt.Errorf("invalid release response: %w", err)
		u.setError(err)
		return err
	}
	version := normalizeVersion(release.TagName)
	if version == "" {
		err := fmt.Errorf("release has no usable version tag")
		u.setError(err)
		return err
	}
	u.mu.Lock()
	u.latestVersion = version
	u.releaseURL = release.HTMLURL
	u.checkedAt = time.Now()
	u.attemptedAt = u.checkedAt
	u.lastErr = ""
	u.mu.Unlock()
	return nil
}

func (u *updateChecker) setError(err error) {
	u.mu.Lock()
	u.lastErr = err.Error()
	u.attemptedAt = time.Now()
	u.mu.Unlock()
}

func (u *updateChecker) get(ctx context.Context) (latest, releaseURL string, checkedAt time.Time, errMsg string) {
	u.mu.Lock()
	age := time.Since(u.attemptedAt)
	fresh := !u.attemptedAt.IsZero() && age < u.interval
	if fresh && u.lastErr != "" && age >= 15*time.Minute {
		fresh = false
	}
	if fresh {
		latest, releaseURL, checkedAt, errMsg = u.latestVersion, u.releaseURL, u.checkedAt, u.lastErr
		u.mu.Unlock()
		return
	}
	u.mu.Unlock()

	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_ = u.refresh(checkCtx)
	cancel()

	u.mu.Lock()
	latest, releaseURL, checkedAt, errMsg = u.latestVersion, u.releaseURL, u.checkedAt, u.lastErr
	if latest != "" {
		errMsg = ""
	}
	u.mu.Unlock()
	return
}

func normalizeVersion(value string) string {
	v := strings.TrimSpace(value)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

func versionParts(value string) []int {
	v := normalizeVersion(value)
	var parts []int
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		n, _ := strconv.Atoi(current.String())
		parts = append(parts, n)
		current.Reset()
	}
	for _, r := range v {
		if r >= '0' && r <= '9' {
			current.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return parts
}

func compareVersions(a, b string) int {
	ap, bp := versionParts(a), versionParts(b)
	if len(ap) == 0 || len(bp) == 0 {
		return 0
	}
	maxLen := len(ap)
	if len(bp) > maxLen {
		maxLen = len(bp)
	}
	for i := 0; i < maxLen; i++ {
		var av, bv int
		if i < len(ap) {
			av = ap[i]
		}
		if i < len(bp) {
			bv = bp[i]
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func updateCommands(repo string) (string, string) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" {
		repo = "jonnevuorela/kytkin"
	}
	base := "https://github.com/" + repo + "/releases/latest/download"
	hub := fmt.Sprintf("curl -fsSL %s/install-hub.sh | sudo bash", base)
	node := fmt.Sprintf("curl -fsSL %s/install-node.sh | sudo bash", base)
	return hub, node
}

func (s *Server) updateStatusFor(ctx context.Context, nodeVersion string) protocol.UpdateStatus {
	status := protocol.UpdateStatus{
		HubVersion:  s.cfg.Version,
		NodeVersion: nodeVersion,
	}
	if s.updater == nil || s.cfg.Version == "" || s.cfg.Version == "dev" {
		return status
	}
	latest, releaseURL, checkedAt, errMsg := s.updater.get(ctx)
	if latest == "" {
		if errMsg != "" {
			status.Error = errMsg
		}
		return status
	}
	status.LatestVersion = latest
	status.ReleaseURL = releaseURL
	if !checkedAt.IsZero() {
		t := checkedAt
		status.CheckedAt = &t
	}
	hubCmd, nodeCmd := updateCommands(s.cfg.UpdateRepo)
	if compareVersions(latest, s.cfg.Version) > 0 {
		status.HubUpdateAvailable = true
		status.HubUpdateCommand = hubCmd
	}
	if nodeVersion != "" && nodeVersion != "dev" && compareVersions(latest, nodeVersion) > 0 {
		status.NodeUpdateAvailable = true
		status.NodeUpdateCommand = nodeCmd
	}
	return status
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	nodeVersion := s.nodeVersion
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.updateStatusFor(r.Context(), nodeVersion))
}
