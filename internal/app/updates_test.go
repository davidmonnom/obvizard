package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
	releases "github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

type releaseRequest func(*http.Request) (*http.Response, error)

func (f releaseRequest) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type testUpdateHost struct{ updater.Host }

func (testUpdateHost) Emit(string, ...any) bool { return true }

func testUpdater(t *testing.T, platform, arch string, send releaseRequest) *updater.Updater {
	t.Helper()
	engine, _ := testUpdaterFor(t, platform, arch, false, send)
	return engine
}

// testUpdaterFor also returns the provider, which the update of an installed
// package downloads from.
func testUpdaterFor(t *testing.T, platform, arch string, packaged bool, send releaseRequest) (*updater.Updater, updater.Provider) {
	t.Helper()
	t.Setenv("GH_TOKEN", "test-token")
	provider, err := releaseProvider(send, packaged)
	if err != nil {
		t.Fatal(err)
	}
	engine := updater.New(testUpdateHost{})
	if err := engine.Init(updater.Config{
		CurrentVersion: "1.9.0", Platform: platform, Arch: arch,
		Providers: []updater.Provider{provider}, Window: updater.WindowNone,
	}); err != nil {
		t.Fatal(err)
	}
	return engine, provider
}

const latestPath = "/repos/davidmonnom/obvizard/releases/latest"
const assetBase = "https://api.github.com/repos/davidmonnom/obvizard/releases/assets/"
const assets = `[
	{"name":"obvizard-linux-arm64.tar.gz"},
	{"name":"obvizard-darwin-amd64.zip"},
	{"name":"obvizard-linux-amd64.tar.gz","url":"` + assetBase + `1"},
	{"name":"obvizard-darwin-arm64.zip","url":"` + assetBase + `2"},
	{"name":"SHA256SUMS","url":"` + assetBase + `3"},
	{"name":"obvizard-linux-amd64.deb","url":"` + assetBase + `4"}
]`

func response(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestReleaseSelection(t *testing.T) {
	for _, tc := range []struct{ platform, arch, filename string }{
		{"darwin", "arm64", "obvizard-darwin-arm64.zip"},
		{"linux", "amd64", "obvizard-linux-amd64.tar.gz"},
		{"darwin", "amd64", ""},
		{"linux", "arm64", ""},
	} {
		t.Run(tc.platform+"-"+tc.arch, func(t *testing.T) {
			engine := testUpdater(t, tc.platform, tc.arch, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == latestPath {
					return response(`{"tag_name":"v1.10.0","assets":` + assets + `}`), nil
				}
				return response(fmt.Sprintf("%x  %s\n", sha256.Sum256(nil), tc.filename)), nil
			})
			r, err := engine.Check(t.Context())
			if tc.filename == "" {
				if err == nil || r != nil {
					t.Fatal("unsupported architecture selected")
				}
			} else if err != nil || r == nil || r.Artifact.Filename != tc.filename || r.Version != "1.10.0" {
				t.Fatalf("release = %+v, %v", r, err)
			}
		})
	}
}

func TestPrivateUpdateDownload(t *testing.T) {
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	files := tar.NewWriter(compressed)
	const binary = "test executable"
	if err := files.WriteHeader(&tar.Header{Name: "obvizard", Mode: 0755, Size: int64(len(binary))}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(files, binary); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(files.Close(), compressed.Close()); err != nil {
		t.Fatal(err)
	}

	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprintf("corrupt=%t", corrupt), func(t *testing.T) {
			engine := testUpdater(t, "linux", "amd64", func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "api.github.com" && req.Header.Get("Authorization") != "Bearer test-token" {
					t.Fatal("missing private release credentials")
				}
				switch req.URL.String() {
				case "https://api.github.com" + latestPath:
					return response(`{"tag_name":"v1.10.0","assets":` + assets + `}`), nil
				case assetBase + "3":
					digest := sha256.Sum256(archive.Bytes())
					if corrupt {
						digest[0] ^= 1
					}
					return response(fmt.Sprintf("%x  obvizard-linux-amd64.tar.gz\n", digest)), nil
				case assetBase + "1":
					redirect := response("")
					redirect.StatusCode = http.StatusFound
					redirect.Header.Set("Location", "https://release-assets.githubusercontent.com/download")
					return redirect, nil
				case "https://release-assets.githubusercontent.com/download":
					if req.Header.Get("Authorization") != "" {
						t.Fatal("token sent to asset host")
					}
					return response(archive.String()), nil
				default:
					t.Fatalf("unexpected URL %s", req.URL)
					return nil, nil
				}
			})
			service := &UpdateService{engine: engine}
			if version, err := service.CheckForUpdates(t.Context()); err != nil || version != "1.10.0" {
				t.Fatalf("check = %q, %v", version, err)
			}
			err := engine.DownloadAndInstall(t.Context())
			if corrupt {
				if err == nil || !strings.Contains(err.Error(), "digest mismatch") {
					t.Fatalf("corrupt archive: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			path := engine.DownloadedPath()
			if filepath.Base(path) != "obvizard" || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), "wails-update-") {
				t.Fatalf("unexpected staging path: %q", path)
			}
			defer os.RemoveAll(filepath.Dir(path))
			if data, err := os.ReadFile(path); err != nil || string(data) != binary {
				t.Fatalf("staged executable: %q, %v", data, err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode()&0111 == 0 {
				t.Fatalf("missing executable bit: %v, %v", info, err)
			}
		})
	}
}

func TestNoPublishedReleaseWithRepositoryAccess(t *testing.T) {
	engine := testUpdater(t, "darwin", "arm64", func(req *http.Request) (*http.Response, error) {
		switch req.URL.RequestURI() {
		case latestPath:
			r := response("")
			r.StatusCode = http.StatusNotFound
			return r, nil
		case "/repos/davidmonnom/obvizard/releases?per_page=1":
			if req.Header.Get("Authorization") != "Bearer test-token" {
				t.Fatal("access check lost authentication")
			}
			return response("[]"), nil
		default:
			t.Fatalf("unexpected request %s", req.URL)
			return nil, nil
		}
	})
	service := &UpdateService{engine: engine}
	if version, err := service.CheckForUpdates(t.Context()); err != nil || version != "" {
		t.Fatalf("expected no updates, got %q, %v", version, err)
	}
}

func TestCheckRejectsUnavailableOrUnverifiedReleases(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		wantError  bool
	}{
		{"same", `{"tag_name":"v1.9.0"}`, 200, false},
		{"older", `{"tag_name":"v1.8.9"}`, 200, false},
		{"no access", "", 404, true},
		{"missing checksum", `{"tag_name":"v2.0.0","assets":[{"name":"obvizard-darwin-arm64.zip"}]}`, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := testUpdater(t, "darwin", "arm64", func(*http.Request) (*http.Response, error) {
				r := response(tc.body)
				r.StatusCode = tc.status
				return r, nil
			})
			service := &UpdateService{engine: engine, available: "1.10.0"}
			if version, err := service.CheckForUpdates(t.Context()); version != "" || (err != nil) != tc.wantError || service.available != "" {
				t.Fatalf("got %q, %v", version, err)
			}
			if err := service.InstallUpdate(t.Context(), "1.10.0"); err == nil {
				t.Fatal("stale update accepted")
			}
		})
	}
}

type testInstaller struct {
	updateEngine
	downloadErr, restartErr error
	downloads, restarts     int
}

func (i *testInstaller) DownloadAndInstall(context.Context) error {
	i.downloads++
	return i.downloadErr
}

func (i *testInstaller) Restart(context.Context) error {
	i.restarts++
	return i.restartErr
}

func TestInstallRequiresIdleQueueAndConfirmedVersion(t *testing.T) {
	engine := &testInstaller{}
	gate := &activity{}
	queue := newJobs(gate)
	service := &UpdateService{engine: engine, gate: gate, available: "1.10.0"}
	install := func() error { return service.InstallUpdate(t.Context(), "1.10.0") }
	// A check or an answer in progress, whatever its state.
	if !gate.begin() || install() == nil {
		t.Fatal("updated during work in progress")
	}
	gate.end()
	if service.InstallUpdate(t.Context(), "2.0.0") == nil || engine.downloads != 0 {
		t.Fatal("unconfirmed download")
	}
	engine.downloadErr = errors.New("bad checksum")
	if install() == nil || engine.restarts != 0 || gate.updating {
		t.Fatal("download failure must release reviews without restarting")
	}
	engine.downloadErr = nil
	engine.restartErr = errors.New("helper error")
	if install() == nil || gate.updating {
		t.Fatal("restart failure blocked reviews")
	}
	engine.restartErr = nil
	if err := install(); err != nil || engine.restarts != 2 || !gate.updating {
		t.Fatalf("restart: %v", err)
	}
	if _, err := queue.add(t.Context(), nil, ReviewRequest{}, nil); err == nil {
		t.Fatal("new review allowed during restart")
	}
}

// Both packaging jobs exercise the exact release archive through Wails before
// uploading it. Stop at staging so the test never replaces its own executable.
func TestPackagedUpdate(t *testing.T) {
	path := os.Getenv("OBVIZARD_UPDATE_ARCHIVE")
	if path == "" {
		t.Skip("run after packaging a release")
	}
	name := archiveName(runtime.GOOS, runtime.GOARCH)
	if name == "" || filepath.Base(path) != name {
		t.Fatalf("unexpected archive for this platform: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := testUpdater(t, runtime.GOOS, runtime.GOARCH, func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case "https://api.github.com" + latestPath:
			return response(`{"tag_name":"v1.10.0","assets":` + assets + `}`), nil
		case assetBase + "3":
			return response(fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name)), nil
		default:
			return response(string(data)), nil
		}
	})
	service := &UpdateService{engine: engine}
	if _, err := service.CheckForUpdates(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := engine.DownloadAndInstall(t.Context()); err != nil {
		t.Fatal(err)
	}
	staged := engine.DownloadedPath()
	if !strings.HasPrefix(filepath.Base(filepath.Dir(staged)), "wails-update-") {
		t.Fatalf("unexpected path %q", staged)
	}
	defer os.RemoveAll(filepath.Dir(staged))
	executable := staged
	if runtime.GOOS == "darwin" {
		if filepath.Base(staged) != "obvizard.app" {
			t.Fatalf("expected the app bundle, got %q", staged)
		}
		if out, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", staged).CombinedOutput(); err != nil {
			t.Fatalf("staged signature: %v, %s", err, out)
		}
		executable = filepath.Join(staged, "Contents", "MacOS", "obvizard")
	}
	if info, err := os.Stat(executable); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 || info.Name() != "obvizard" {
		t.Fatalf("expected a runnable Obvizard executable: %v, %v", info, err)
	}
}

func TestAssetFollowsTheInstallation(t *testing.T) {
	for _, tc := range []struct {
		platform, arch string
		packaged       bool
		want           string
	}{
		{"linux", "amd64", false, "obvizard-linux-amd64.tar.gz"},
		{"linux", "amd64", true, "obvizard-linux-amd64.deb"},
		{"darwin", "arm64", false, "obvizard-darwin-arm64.zip"},
		{"darwin", "arm64", true, ""},
		{"linux", "arm64", true, ""},
	} {
		if got := assetName(tc.platform, tc.arch, tc.packaged); got != tc.want {
			t.Errorf("%s/%s packaged=%t: %q", tc.platform, tc.arch, tc.packaged, got)
		}
	}
	match := matchAsset(true)
	listed := []releases.ReleaseAsset{{Name: "obvizard-linux-amd64.tar.gz"}, {Name: "obvizard-linux-amd64.deb"}}
	if got := match(updater.CheckRequest{Platform: "linux", Arch: "amd64"}, listed); got != 1 {
		t.Fatalf("package not selected: %d", got)
	}
	if got := match(updater.CheckRequest{Platform: "linux", Arch: "amd64"}, listed[:1]); got != -1 {
		t.Fatalf("archive offered to an installed package: %d", got)
	}
}

type recordedEvents struct{ stages []UpdateStage }

func (r *recordedEvents) Emit(_ string, data ...any) bool {
	r.stages = append(r.stages, data[0].(UpdateProgress).Stage)
	return true
}

func TestPackageUpdateInstallsOnlyTheVerifiedPackage(t *testing.T) {
	const content = "debian package"
	digest := sha256.Sum256([]byte(content))
	for _, tc := range []struct {
		name       string
		release    *updater.Release
		downloaded string
		installErr error
		wantShown  string
		installs   int
	}{
		{name: "verified", downloaded: content, installs: 1},
		{name: "corrupt", downloaded: content + "!"},
		{name: "unchecked", release: &updater.Release{Version: "1.10.0"}, downloaded: content},
		{name: "dismissed", downloaded: content, installErr: updateError("closed"), wantShown: "closed", installs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := tc.release
			if release == nil {
				release = &updater.Release{Version: "1.10.0", Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest[:]}}
			}
			events := &recordedEvents{}
			var staged string
			installs, restarts := 0, 0
			engine := &packageEngine{
				events: events,
				check:  func(context.Context) (*updater.Release, error) { return release, nil },
				download: func(_ context.Context, r *updater.Release, dst io.Writer, progress func(int64, int64)) error {
					if r != release {
						t.Fatal("downloaded another release than the one checked")
					}
					progress(int64(len(tc.downloaded)), int64(len(tc.downloaded)))
					_, err := io.WriteString(dst, tc.downloaded)
					return err
				},
				install: func(_ context.Context, path string) error {
					installs++
					staged = path
					data, err := os.ReadFile(path)
					if err != nil || string(data) != content || filepath.Base(path) != packageAsset {
						t.Fatalf("package handed to apt: %q, %q, %v", path, data, err)
					}
					if info, err := os.Stat(filepath.Dir(path)); err != nil || info.Mode().Perm() != 0o700 {
						t.Fatalf("others can replace the package: %v, %v", info, err)
					}
					return tc.installErr
				},
				restart: func() error { restarts++; return nil },
			}
			gate := &activity{}
			service := &UpdateService{engine: engine, gate: gate}
			if err := service.InstallUpdate(t.Context(), "1.10.0"); err == nil || installs != 0 {
				t.Fatal("installed without a check")
			}
			version, err := service.CheckForUpdates(t.Context())
			if tc.name == "unchecked" {
				if err == nil || version != "" {
					t.Fatalf("release without checksum offered: %q, %v", version, err)
				}
				// Even if the service were bypassed, the engine refuses it.
				if engine.DownloadAndInstall(t.Context()) == nil || installs != 0 {
					t.Fatal("installed a release without checksum")
				}
				return
			}
			if err != nil || version != "1.10.0" {
				t.Fatalf("check = %q, %v", version, err)
			}
			err = service.InstallUpdate(t.Context(), version)
			ok := tc.name == "verified"
			if (err == nil) != ok || installs != tc.installs || (restarts == 1) != ok || gate.updating != ok {
				t.Fatalf("err = %v, installs = %d, restarts = %d, updating = %t", err, installs, restarts, gate.updating)
			}
			if tc.wantShown != "" && err.Error() != tc.wantShown {
				t.Fatalf("message = %q", err)
			}
			if staged != "" {
				if _, err := os.Stat(filepath.Dir(staged)); !os.IsNotExist(err) {
					t.Fatalf("download left behind: %v", err)
				}
			}
			want := []UpdateStage{UpdateDownloading, UpdateDownloading, UpdateVerifying}
			if tc.installs == 1 {
				want = append(want, UpdateAuthorizing)
			}
			if ok {
				want = append(want, UpdateRestarting)
			}
			if !slices.Equal(events.stages, want) {
				t.Fatalf("stages = %v", events.stages)
			}
		})
	}
}

// The Linux job runs the release's package through Wails' provider and this
// engine before uploading it. Reading it replaces installing it.
func TestPackageRelease(t *testing.T) {
	path := os.Getenv("OBVIZARD_UPDATE_PACKAGE")
	if path == "" {
		t.Skip("run after building the package")
	}
	if filepath.Base(path) != packageAsset {
		t.Fatalf("unexpected package: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checker, provider := testUpdaterFor(t, "linux", "amd64", true, func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case "https://api.github.com" + latestPath:
			return response(`{"tag_name":"v1.10.0","assets":` + assets + `}`), nil
		case assetBase + "3":
			return response(fmt.Sprintf("%x  %s\n", sha256.Sum256(data), packageAsset)), nil
		default:
			return response(string(data)), nil
		}
	})
	engine := newPackageEngine(checker.Check, provider, nil, nil)
	var fields []byte
	engine.install = func(ctx context.Context, staged string) error {
		got, err := os.ReadFile(staged)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("staged package differs: %v", err)
		}
		fields, err = exec.CommandContext(ctx, "dpkg-deb", "--field", staged, "Package", "Architecture").Output()
		return err
	}
	service := &UpdateService{engine: engine}
	if version, err := service.CheckForUpdates(t.Context()); err != nil || version != "1.10.0" {
		t.Fatalf("check = %q, %v", version, err)
	}
	if err := engine.DownloadAndInstall(t.Context()); err != nil {
		t.Fatal(err)
	}
	if string(fields) != "Package: obvizard\nArchitecture: amd64\n" {
		t.Fatalf("package fields: %q", fields)
	}
}
