package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
	releases "github.com/wailsapp/wails/v3/pkg/updater/providers/github"

	"obvizard/internal/github"
)

const releaseRepo = "davidmonnom/obvizard"

// archiveName is the release asset Wails swaps the app with.
func archiveName(platform, arch string) string {
	switch platform + "/" + arch {
	case "darwin/arm64":
		return "obvizard-darwin-arm64.zip"
	case "linux/amd64":
		return "obvizard-linux-amd64.tar.gz"
	default:
		return ""
	}
}

// assetName is the release asset this installation updates from: the
// package when Obvizard was installed from one, the archive otherwise.
func assetName(platform, arch string, packaged bool) string {
	if packaged {
		if platform+"/"+arch == "linux/amd64" {
			return packageAsset
		}
		return ""
	}
	return archiveName(platform, arch)
}

func matchAsset(packaged bool) func(updater.CheckRequest, []releases.ReleaseAsset) int {
	return func(req updater.CheckRequest, assets []releases.ReleaseAsset) int {
		name := assetName(req.Platform, req.Arch, packaged)
		for i, asset := range assets {
			if name != "" && asset.Name == name {
				return i
			}
		}
		return -1
	}
}

// Resolve credentials at request time so signing in with gh works without
// restarting. Never forward a token to the storage host on a release redirect.
type releaseTransport struct {
	base http.RoundTripper
}

func (t releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.User != nil || req.Method != http.MethodGet {
		return nil, errors.New("invalid release request")
	}
	req = req.Clone(req.Context())
	req.Header.Del("Authorization")
	if req.URL.Host == "api.github.com" && strings.HasPrefix(req.URL.Path, "/repos/"+releaseRepo+"/releases/") {
		if token := github.Token(req.Context()); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	} else if !strings.HasSuffix(req.URL.Host, ".githubusercontent.com") {
		return nil, errors.New("unexpected release host")
	}
	resp, err := t.base.RoundTrip(req)
	// GitHub returns 404 both before the first stable release and when the
	// token lacks access. Only let Wails report "up to date" in the first case.
	if err == nil && resp.StatusCode == http.StatusNotFound {
		if req.URL.Host == "api.github.com" && req.URL.Path == "/repos/"+releaseRepo+"/releases/latest" {
			list := req.Clone(req.Context())
			list.URL.Path = "/repos/" + releaseRepo + "/releases"
			list.URL.RawQuery = "per_page=1"
			list.Header.Set("Accept", "application/vnd.github+json")
			if access, err := t.base.RoundTrip(list); err == nil {
				access.Body.Close()
				if access.StatusCode == http.StatusOK {
					return resp, nil
				}
			}
		}
		resp.Body.Close()
		return nil, errors.New("release unavailable")
	}
	return resp, err
}

func releaseProvider(base http.RoundTripper, packaged bool) (updater.Provider, error) {
	return releases.New(releases.Config{
		Repository:    releaseRepo,
		AssetMatcher:  matchAsset(packaged),
		ChecksumAsset: "SHA256SUMS",
		HTTPClient:    &http.Client{Transport: releaseTransport{base}, Timeout: 5 * time.Minute},
	})
}

type updateEngine interface {
	Check(context.Context) (*updater.Release, error)
	DownloadAndInstall(context.Context) error
	Restart(context.Context) error
}

// UpdateService keeps the release and its verification data on the Go side.
// Only the version the user actually saw can be installed.
type UpdateService struct {
	current string
	// gate tells whether checks or answers are in progress.
	gate      *activity
	engine    updateEngine
	mu        sync.Mutex
	available string
}

func newUpdateService(version string, gate *activity) *UpdateService {
	return &UpdateService{current: version, gate: gate}
}

func (s *UpdateService) ServiceStartup(context.Context, application.ServiceOptions) error {
	app := application.Get()
	if !application.System.IsDesktop() || app.Env.Info().Debug || archiveName(runtime.GOOS, runtime.GOARCH) == "" {
		return nil
	}
	// The macOS payload replaces a whole bundle, never a standalone executable.
	if runtime.GOOS == "darwin" {
		exe, err := os.Executable()
		if err != nil || !strings.HasSuffix(exe, ".app/Contents/MacOS/obvizard") {
			return nil
		}
	}
	packaged := runtime.GOOS == "linux" && installedByPackage()
	provider, err := releaseProvider(http.DefaultTransport, packaged)
	if err != nil {
		return err
	}
	if err := app.Updater.Init(updater.Config{
		CurrentVersion: s.current,
		Providers:      []updater.Provider{provider},
		Window:         updater.WindowNone,
	}); err != nil {
		return err
	}
	s.engine = app.Updater
	if packaged {
		// Wails still finds the release; installing it is the package's job.
		s.engine = newPackageEngine(app.Updater.Check, provider, app.Event, app.Quit)
	}
	return nil
}

// CheckForUpdates checks stable releases without downloading the app.
func (s *UpdateService) CheckForUpdates(ctx context.Context) (string, error) {
	if !s.mu.TryLock() {
		return "", errors.New("An update is already in progress.")
	}
	defer s.mu.Unlock()
	if s.engine == nil {
		return "", errors.New("Updates are available in the packaged desktop app.")
	}
	s.available = ""
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	release, err := s.engine.Check(ctx)
	if err != nil {
		return "", errors.New("Could not check GitHub Releases. Check your connection, repository access and gh auth status.")
	}
	if release == nil {
		return "", nil
	}
	// Wails accepts missing checksum sidecars by default. Our releases require one.
	v := release.Verification
	if v == nil || v.DigestAlgo != "sha256" || len(v.Digest) != sha256.Size {
		return "", errors.New("The release is missing a valid SHA-256 checksum.")
	}
	s.available = release.Version
	return s.available, nil
}

// InstallUpdate downloads and verifies the update, then hands the swap to
// Wails' restart helper or, for an installed package, the package to apt.
func (s *UpdateService) InstallUpdate(ctx context.Context, version string) error {
	if !s.mu.TryLock() {
		return errors.New("An update is already in progress.")
	}
	defer s.mu.Unlock()
	if version == "" || version != s.available || s.engine == nil {
		return errors.New("Check for updates again before installing.")
	}
	if !s.gate.beginUpdate() {
		return errors.New("Finish or stop all checks and chat replies before updating.")
	}
	if err := s.engine.DownloadAndInstall(ctx); err != nil {
		s.gate.cancelUpdate()
		if shown := updateError(""); errors.As(err, &shown) {
			return errors.New(string(shown))
		}
		return errors.New("Could not download or verify the update. Check your GitHub access and that the installation folder is writable.")
	}
	if err := s.engine.Restart(ctx); err != nil {
		s.gate.cancelUpdate()
		return errors.New("Could not start the update helper. Reopen Obvizard and try again.")
	}
	s.available = ""
	return nil
}
