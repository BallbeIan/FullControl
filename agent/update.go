package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Updating from GitHub. The release page https://github.com/BallbeIan/FullControl/releases/latest always points at the
// newest release that is not a pre-release, so asking where it redirects tells us the newest version without any API
// (and without its rate limits). The installer and its .sha256 file are then fetched from that release's download URLs.
//
// What this does and does not protect against: everything travels over HTTPS from github.com, only that one repository's
// releases are used, the download must match the checksum published next to it, and a human confirms before anything is
// installed. The checksum comes from the same release as the installer, so it guards against a damaged or truncated
// download but not against someone who controls the release itself. That is what code signing is for: once this
// installation is signed, an unsigned or badly signed update is refused (see update_windows.go).

const defaultReleasesURL = "https://github.com/BallbeIan/FullControl/releases"

// updateSource is where releases come from. Only tests use anything but the real repository, and only on this PC's own
// loopback address.
type updateSource struct{ releasesURL string }

func sourceFromEnvironment() updateSource {
	if v := os.Getenv("FULLCONTROL_UPDATE_BASE"); v != "" && isLoopbackURL(v) {
		return updateSource{releasesURL: strings.TrimRight(v, "/")}
	}
	return updateSource{releasesURL: defaultReleasesURL}
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

var tagPattern = regexp.MustCompile(`^v\d+(\.\d+)*$`)

// versionParts reads "1.3", "v1.10" or "dev" as numbers; anything that is not a plain version counts as 0.
func versionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	var parts []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return []int{0}
		}
		parts = append(parts, n)
	}
	return parts
}

// isNewer reports whether version a is newer than version b ("1.10" is newer than "1.9").
func isNewer(a, b string) bool {
	x, y := versionParts(a), versionParts(b)
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}

func (s updateSource) client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// latestVersion asks where /releases/latest redirects to, and returns that release's tag (for example "v1.3").
func (s updateSource) latestVersion(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.releasesURL+"/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "FullControl-agent")
	resp, err := s.client(20 * time.Second).Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach GitHub to look for updates: %w", err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode < 300 || resp.StatusCode > 399 || loc == "" {
		return "", fmt.Errorf("GitHub did not name a latest release (answered %s)", resp.Status)
	}
	tag := path.Base(strings.TrimRight(strings.SplitN(loc, "?", 2)[0], "/"))
	if !tagPattern.MatchString(tag) {
		return "", fmt.Errorf("the latest release %q does not have a normal version number", tag)
	}
	return tag, nil
}

// installerNames are the file names of a release's installer and checksum.
func installerNames(tag string) (installer, checksum string) {
	installer = "FullControl-agent-Setup-" + strings.TrimPrefix(tag, "v") + ".exe"
	return installer, installer + ".sha256"
}

func (s updateSource) assetURL(tag, name string) string {
	return s.releasesURL + "/download/" + tag + "/" + name
}

func (s updateSource) get(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "FullControl-agent")
	// Downloads are redirected (GitHub serves release files from another address), so follow redirects here, over HTTPS only.
	c := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if r.URL.Scheme != "https" && !isLoopbackURL(r.URL.String()) {
			return errors.New("refusing to follow a redirect to a non-HTTPS address")
		}
		return nil
	}}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is bigger than the %d MB allowed", rawURL, limit>>20)
	}
	return data, nil
}

// parseChecksumFile reads "<64 hex characters>  <file name>" (as sha256sum writes it) and returns the checksum.
func parseChecksumFile(text, fileName string) (string, error) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) >= 1 && len(f[0]) == 64 {
			if _, err := hex.DecodeString(f[0]); err == nil && (len(f) == 1 || strings.TrimPrefix(f[1], "*") == fileName) {
				return strings.ToLower(f[0]), nil
			}
		}
	}
	return "", errors.New("the checksum file for " + fileName + " is not in the expected format")
}

// downloadInstaller fetches the installer of a release into dir and returns its path, but only if it matches the
// checksum published with it.
func (s updateSource) downloadInstaller(ctx context.Context, tag, dir string) (string, error) {
	name, sumName := installerNames(tag)
	sumText, err := s.get(ctx, s.assetURL(tag, sumName), 4096)
	if err != nil {
		return "", fmt.Errorf("could not get the checksum: %w", err)
	}
	want, err := parseChecksumFile(string(sumText), name)
	if err != nil {
		return "", err
	}
	data, err := s.get(ctx, s.assetURL(tag, name), 200<<20)
	if err != nil {
		return "", fmt.Errorf("could not download the installer: %w", err)
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return "", errors.New("the downloaded installer does not match its published checksum, so it was not used")
	}
	dest := filepath.Join(dir, name)
	if err := os.WriteFile(dest, data, 0o700); err != nil {
		return "", err
	}
	return dest, nil
}
