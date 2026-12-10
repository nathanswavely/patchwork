package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/safehttp"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// The update notice (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
//
// A quilt whose admins turned the switch on fetches one file once a day: the
// release source's release.json (docs/adr/085). What it finds is stated on
// the admin panel's Overview and rung once on the instance admins' bell. It
// never updates anything.
//
// Three properties are the record's and are held by tests beside this file:
// the request carries nothing about this instance, nothing is fetched while
// the switch is off, and a newer release replaces an unread bell instead of
// adding a second.

// releaseInfo is the part of release.json this reads. Breaking and
// IrreversibleMigrations are pointers because docs/adr/085 says absence is
// not false: a file without the flag is "ask a person", and the page says so.
type releaseInfo struct {
	Version                string `json:"version"`
	Summary                string `json:"summary"`
	Breaking               *bool  `json:"breaking"`
	IrreversibleMigrations *bool  `json:"irreversible_migrations"`
}

// updateState is what the last check found, stored whole in one setting.
type updateState struct {
	CheckedAt string       `json:"checked_at,omitempty"`
	Failed    bool         `json:"failed,omitempty"`
	Latest    *releaseInfo `json:"latest,omitempty"`
	// The version the bell last rang for, so a release rings once however
	// many days it stays the latest.
	NotifiedVersion string `json:"notified_version,omitempty"`
}

const (
	// A day, less an hour: the check rides the hourly sweep, and a full 24
	// hours would drift a tick later every day.
	updateCheckEvery = 23 * time.Hour
	// release.json is a few hundred bytes. Anything larger is not one.
	releaseFileLimit  = 64 << 10
	releaseSummaryMax = 200
)

var releaseVersionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// fetchRelease reads the release source. A variable so tests can stand in
// for the network; the real one is the only outbound call in this file.
var fetchRelease = fetchReleaseFile

// releaseRequest builds the one request a check makes. It says nothing
// about this instance: no domain, no version, no id and no counts, only a
// product name every instance shares.
func releaseRequest(source string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Patchwork")
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func fetchReleaseFile(source string) (*releaseInfo, error) {
	req, err := releaseRequest(source)
	if err != nil {
		return nil, err
	}
	resp, err := safehttp.NewClient(10 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release source answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, releaseFileLimit))
	if err != nil {
		return nil, err
	}
	return parseRelease(body)
}

// parseRelease reads a release.json. The file is somebody else's input: the
// version must look like one, and the summary is cut and kept as plain text.
func parseRelease(body []byte) (*releaseInfo, error) {
	var info releaseInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, fmt.Errorf("release source did not answer with release.json: %w", err)
	}
	info.Version = strings.TrimSpace(info.Version)
	if !releaseVersionPattern.MatchString(info.Version) {
		return nil, fmt.Errorf("release source names no version")
	}
	summary := []rune(strings.Join(strings.Fields(info.Summary), " "))
	if len(summary) > releaseSummaryMax {
		summary = summary[:releaseSummaryMax]
	}
	info.Summary = string(summary)
	return &info, nil
}

// versionNumbers parses "v0.41.0" or "0.41.0". ok is false for anything
// else, a development build's "dev" included.
func versionNumbers(v string) (n [3]int, ok bool) {
	m := releaseVersionPattern.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return n, false
	}
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return n, true
}

// newerRelease reports whether latest is a later version than running. A
// build with no version of its own (a development build) is never told a
// release is newer, because nothing here can say that it is.
func newerRelease(latest, running string) bool {
	l, ok := versionNumbers(latest)
	if !ok {
		return false
	}
	r, ok := versionNumbers(running)
	if !ok {
		return false
	}
	for i := range l {
		if l[i] != r[i] {
			return l[i] > r[i]
		}
	}
	return false
}

func loadUpdateState(db *database.DB) updateState {
	var st updateState
	if v, ok := settings.Get(db, settings.KeyUpdateState); ok {
		_ = json.Unmarshal([]byte(v), &st)
	}
	return st
}

func saveUpdateState(db *database.DB, st updateState) {
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	if err := settings.Set(db, settings.KeyUpdateState, string(b)); err != nil {
		log.Printf("update check: could not record the result: %v", err)
	}
}

// CheckForUpdate fetches the release source if the switch is on and a day
// has passed, records what it found, and rings the instance admins once for
// a release newer than the one running. force skips the daily wait; it is
// how turning the switch on answers at once.
//
// Called from the hourly sweep. With the switch off it returns before
// anything is fetched.
func CheckForUpdate(db *database.DB, cfg *config.Config, force bool) {
	if cfg == nil || !settings.UpdateCheckEnabled(db) {
		return
	}
	st := loadUpdateState(db)
	if !force && st.CheckedAt != "" {
		if last, err := clock.Parse(st.CheckedAt); err == nil && time.Since(last) < updateCheckEvery {
			return
		}
	}

	info, err := fetchRelease(cfg.Instance.ReleaseSourceURL())
	st.CheckedAt = clock.Now()
	if err != nil {
		// Keep what the last good check found: a source that is down for a
		// day has not withdrawn its release.
		st.Failed = true
		saveUpdateState(db, st)
		log.Printf("update check: %v", err)
		return
	}
	st.Failed = false
	st.Latest = info

	if newerRelease(info.Version, Version) && st.NotifiedVersion != info.Version {
		// One bell, not one per release: an admin three releases behind
		// reads about the newest. A bell already read is left alone.
		if _, err := db.Exec(`DELETE FROM notifications WHERE type = ? AND read_at IS NULL`,
			string(notifications.AdminUpdateAvailable)); err != nil {
			log.Printf("update check: could not clear the earlier notice: %v", err)
		}
		body := "This quilt runs " + Version + ". Nothing updates by itself. Overview says what the release changes."
		notifyNow(notifications.Event{
			Type:  notifications.AdminUpdateAvailable,
			Title: info.Version + " of Patchwork is available",
			Body:  body,
			Link:  weblink.AdminOverview(),
		})
		st.NotifiedVersion = info.Version
	}
	saveUpdateState(db, st)
}

// forgetUpdateState drops what the last check found. Turning the switch off
// calls it, so Overview never states a release from a check nobody is
// running any more.
func forgetUpdateState(db *database.DB) {
	_ = settings.Unset(db, settings.KeyUpdateState)
}

// overviewRelease is a newer release as the admin panel's Overview states
// it. The flags stay three-valued: a missing one is omitted and the page
// says to read the notes.
type overviewRelease struct {
	Version                string `json:"version"`
	Summary                string `json:"summary"`
	Breaking               *bool  `json:"breaking,omitempty"`
	IrreversibleMigrations *bool  `json:"irreversible_migrations,omitempty"`
	NotesURL               string `json:"notes_url,omitempty"`
}

// overviewUpdate is the Overview's version line: what is running always,
// and what the last check found only while the switch is on.
type overviewUpdate struct {
	Running      string `json:"running"`
	CheckEnabled bool   `json:"check_enabled"`
	// The release source's page for a person, when the source is a GitHub
	// repository's releases. A link an admin clicks is not a call the
	// server makes, so it is here with the switch off too.
	ReleasesURL string           `json:"releases_url,omitempty"`
	CheckedAt   string           `json:"checked_at,omitempty"`
	CheckFailed bool             `json:"check_failed"`
	Available   *overviewRelease `json:"available,omitempty"`
}

var githubReleaseSource = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+)/releases/`)

// releasePages derives the two links a person follows from the address the
// server fetches. Only a GitHub repository's releases have a known shape;
// any other source gets no link, since a guessed one would be worse.
func releasePages(source, version string) (releases, notes string) {
	m := githubReleaseSource.FindStringSubmatch(source)
	if m == nil {
		return "", ""
	}
	releases = "https://github.com/" + m[1] + "/" + m[2] + "/releases"
	if version != "" {
		notes = releases + "/tag/" + version
	}
	return releases, notes
}

func buildOverviewUpdate(db *database.DB, cfg *config.Config) overviewUpdate {
	out := overviewUpdate{Running: Version}
	source := config.DefaultReleaseSource
	if cfg != nil {
		source = cfg.Instance.ReleaseSourceURL()
	}
	out.ReleasesURL, _ = releasePages(source, "")
	if !settings.UpdateCheckEnabled(db) {
		return out
	}
	out.CheckEnabled = true
	st := loadUpdateState(db)
	out.CheckedAt = st.CheckedAt
	out.CheckFailed = st.Failed
	if st.Latest != nil && newerRelease(st.Latest.Version, Version) {
		_, notes := releasePages(source, st.Latest.Version)
		out.Available = &overviewRelease{
			Version:                st.Latest.Version,
			Summary:                st.Latest.Summary,
			Breaking:               st.Latest.Breaking,
			IrreversibleMigrations: st.Latest.IrreversibleMigrations,
			NotesURL:               notes,
		}
	}
	return out
}
