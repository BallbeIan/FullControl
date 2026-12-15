package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestVersionsAreComparedAsNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		newer bool
	}{
		{"1.4", "1.3", true}, {"1.3", "1.3", false}, {"1.2", "1.3", false},
		{"1.10", "1.9", true}, {"v2.0", "1.99", true}, {"1.3.1", "1.3", true}, {"1.3", "1.3.0", false},
		{"1.0", "dev", true}, {"dev", "1.0", false}, {"1.3", "9.9", false},
	} {
		if got := isNewer(c.a, c.b); got != c.newer {
			t.Errorf("isNewer(%q, %q) = %v, want %v", c.a, c.b, got, c.newer)
		}
	}
}

func TestOnlyLoopbackHTTPIsAllowedForTestSources(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://127.0.0.1:5000": true, "http://[::1]:80/x": true,
		"http://example.com": false, "https://127.0.0.1": false, "http://192.168.1.5": false, "ftp://127.0.0.1": false,
	} {
		if isLoopbackURL(raw) != want {
			t.Errorf("isLoopbackURL(%q) should be %v", raw, want)
		}
	}
	t.Setenv("FULLCONTROL_UPDATE_BASE", "http://evil.example/releases")
	if got := sourceFromEnvironment().releasesURL; got != defaultReleasesURL {
		t.Fatalf("a non-loopback override must be ignored, got %s", got)
	}
}

// fakeGitHub serves what github.com does: /releases/latest redirects to the newest tag, and release files are downloads.
func fakeGitHub(t *testing.T, latest string, files map[string][]byte) updateSource {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/"+latest, http.StatusFound)
	})
	mux.HandleFunc("/releases/download/", func(w http.ResponseWriter, r *http.Request) {
		// /releases/download/<tag>/<file>
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/releases/download/"), "/")
		if data, ok := files[parts[1]]; ok && parts[0] == latest {
			w.Write(data)
			return
		}
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return updateSource{releasesURL: srv.URL + "/releases"}
}

func TestFindsTheLatestRelease(t *testing.T) {
	src := fakeGitHub(t, "v1.4", nil)
	tag, err := src.latestVersion(context.Background())
	if err != nil || tag != "v1.4" {
		t.Fatalf("got %q, %v", tag, err)
	}
}

func TestRefusesAnOddLookingTag(t *testing.T) {
	src := fakeGitHub(t, "v1.4-beta", nil)
	if tag, err := src.latestVersion(context.Background()); err == nil {
		t.Fatalf("accepted %q", tag)
	}
}

func releaseFiles(version string, installer []byte, sum string) map[string][]byte {
	name, sumName := installerNames("v" + version)
	if sum == "" {
		h := sha256.Sum256(installer)
		sum = hex.EncodeToString(h[:])
	}
	return map[string][]byte{name: installer, sumName: []byte(sum + "  " + name + "\n")}
}

func TestDownloadsAndVerifiesTheInstaller(t *testing.T) {
	installer := []byte("MZ pretend installer")
	src := fakeGitHub(t, "v1.4", releaseFiles("1.4", installer, ""))
	dir := t.TempDir()
	path, err := src.downloadInstaller(context.Background(), "v1.4", dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(installer) || !strings.HasSuffix(path, "FullControl-agent-Setup-1.4.exe") {
		t.Fatalf("wrong file %s: %q", path, got)
	}
}

func TestRefusesAnInstallerThatDoesNotMatchItsChecksum(t *testing.T) {
	wrongSum := strings.Repeat("0", 64)
	src := fakeGitHub(t, "v1.4", releaseFiles("1.4", []byte("tampered"), wrongSum))
	dir := t.TempDir()
	if _, err := src.downloadInstaller(context.Background(), "v1.4", dir); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected a checksum failure, got %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("a file that failed verification was left on disk")
	}
}

func TestRefusesAMissingOrBrokenChecksumFile(t *testing.T) {
	name, _ := installerNames("v1.4")
	src := fakeGitHub(t, "v1.4", map[string][]byte{name: []byte("installer")}) // no .sha256
	if _, err := src.downloadInstaller(context.Background(), "v1.4", t.TempDir()); err == nil {
		t.Fatal("installed without a checksum")
	}
	_, sumName := installerNames("v1.4")
	src = fakeGitHub(t, "v1.4", map[string][]byte{name: []byte("installer"), sumName: []byte("not a checksum")})
	if _, err := src.downloadInstaller(context.Background(), "v1.4", t.TempDir()); err == nil {
		t.Fatal("accepted a checksum file in the wrong format")
	}
}

func TestChecksumFileFormats(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	for _, text := range []string{sum + "  FullControl-agent-Setup-1.4.exe\n", sum + " *FullControl-agent-Setup-1.4.exe", sum, "\n" + strings.ToUpper(sum) + "  FullControl-agent-Setup-1.4.exe"} {
		got, err := parseChecksumFile(text, "FullControl-agent-Setup-1.4.exe")
		if err != nil || got != sum {
			t.Errorf("%q: got %q, %v", text, got, err)
		}
	}
	if _, err := parseChecksumFile(sum+"  other-file.exe", "FullControl-agent-Setup-1.4.exe"); err == nil {
		t.Error("accepted a checksum that names a different file")
	}
}
