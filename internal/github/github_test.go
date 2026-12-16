package github_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/github"
	"eucli-tpl/internal/model"
)

type staticResolver struct {
	info github.TokenInfo
}

func (s staticResolver) Resolve(_ context.Context) github.TokenInfo { return s.info }

func buildZipBytes(t *testing.T, entries map[string]struct {
	body    string
	symlink bool
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, spec := range entries {
		hdr := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		if spec.symlink {
			hdr.SetMode(os.ModeSymlink | 0o777)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("create zip header %s: %v", name, err)
		}
		if _, err := w.Write([]byte(spec.body)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestAutoTokenResolverPrecedenceAndAnonymousFallback(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "tok-gh-1")
	t.Setenv("GH_TOKEN", "tok-gh-2")
	r := github.NewAutoTokenResolver()
	r.GHCommand = "definitely-not-installed-gh-binary-xyz"

	got := r.Resolve(context.Background())
	if got.Token != "tok-gh-1" || got.Source != github.AuthSourceEnvGitHubToken {
		t.Fatalf("expected GITHUB_TOKEN precedence, got %+v", got)
	}

	t.Setenv("GITHUB_TOKEN", "")
	got = r.Resolve(context.Background())
	if got.Token != "tok-gh-2" || got.Source != github.AuthSourceEnvGHToken {
		t.Fatalf("expected GH_TOKEN fallback, got %+v", got)
	}

	t.Setenv("GH_TOKEN", "")
	got = r.Resolve(context.Background())
	if got.Token != "" || got.Source != github.AuthSourceAnonymous {
		t.Fatalf("expected clean anonymous fallback when gh missing, got %+v", got)
	}
}

func TestHTTPFetcherSingleFilePublicPrivateAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/repos/alice/pub/contents/docs/hello.md":
			if r.Header.Get("Accept") != "application/vnd.github.raw" {
				http.Error(w, "missing raw accept", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte("# Hello " + r.URL.Query().Get("ref") + " auth=" + auth))
		case "/repos/alice/priv/contents/secret.txt":
			if auth != "Bearer valid-token" {
				if auth != "" {
					http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
				} else {
					http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
				}
				return
			}
			_, _ = w.Write([]byte("PRIVATE_OK"))
		case "/repos/alice/pub/contents/is-a-dir":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"name":"a.txt","type":"file"}]`))
		case "/repos/alice/rate/contents/a.txt":
			w.Header().Set("X-RateLimit-Remaining", "0")
			http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := model.DefaultConfig()
	cfg.GitHubAPIBase = srv.URL

	// 1. Public repo works anonymously without token.
	anonFetcher := github.NewHTTPFetcher(staticResolver{github.TokenInfo{Source: github.AuthSourceAnonymous}})
	stage1 := t.TempDir()
	res, err := anonFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e1", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/pub", Ref: "v1.0.0", SubPath: "docs/hello.md",
	}, cfg, stage1)
	if err != nil {
		t.Fatalf("public anonymous fetch failed: %v", err)
	}
	raw, _ := os.ReadFile(res.LocalPath)
	if string(raw) != "# Hello v1.0.0 auth=" {
		t.Fatalf("unexpected file body: %q", string(raw))
	}

	// 2. When token exists, even public repo sends Bearer token; private repo succeeds!
	authedFetcher := github.NewHTTPFetcher(staticResolver{github.TokenInfo{Token: "valid-token", Source: github.AuthSourceGHCLI}})
	resPub, err := authedFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e2", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/pub", Ref: "main", SubPath: "docs/hello.md",
	}, cfg, t.TempDir())
	if err != nil {
		t.Fatalf("public authed fetch failed: %v", err)
	}
	rawPub, _ := os.ReadFile(resPub.LocalPath)
	if !strings.Contains(string(rawPub), "auth=Bearer valid-token") {
		t.Fatalf("expected Bearer auth header on public repo when logged in, got %q", string(rawPub))
	}

	resPriv, err := authedFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e3", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/priv", SubPath: "secret.txt",
	}, cfg, t.TempDir())
	if err != nil {
		t.Fatalf("private authed fetch failed: %v", err)
	}
	rawPriv, _ := os.ReadFile(resPriv.LocalPath)
	if string(rawPriv) != "PRIVATE_OK" {
		t.Fatalf("private body = %q, want PRIVATE_OK", string(rawPriv))
	}

	// 3. Private repo anonymously returns SOURCE_NOT_FOUND with gh login hint.
	_, err = anonFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e4", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/priv", SubPath: "secret.txt",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "SOURCE_NOT_FOUND" || !strings.Contains(err.Error(), "gh") {
		t.Fatalf("expected SOURCE_NOT_FOUND with gh login hint, got %v", err)
	}

	// 4. Bad token returns GITHUB_AUTH_FAILED (never masks 401).
	badFetcher := github.NewHTTPFetcher(staticResolver{github.TokenInfo{Token: "expired", Source: github.AuthSourceGHCLI}})
	_, err = badFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e5", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/priv", SubPath: "secret.txt",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "GITHUB_AUTH_FAILED" {
		t.Fatalf("expected GITHUB_AUTH_FAILED on 401, got %v", err)
	}

	// 5. Rate limit returns GITHUB_RATE_LIMITED.
	_, err = anonFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e6", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/rate", SubPath: "a.txt",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "GITHUB_RATE_LIMITED" {
		t.Fatalf("expected GITHUB_RATE_LIMITED, got %v", err)
	}

	// 6. Directory JSON response when kind=file fails fast with SOURCE_INVALID.
	_, err = anonFetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "e7", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile,
		Repo: "alice/pub", SubPath: "is-a-dir",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "SOURCE_INVALID" {
		t.Fatalf("expected SOURCE_INVALID when file path is directory, got %v", err)
	}
}

func TestHTTPFetcherZipballWholeSubpathRedirectSecurityAndCache(t *testing.T) {
	goodZip := buildZipBytes(t, map[string]struct {
		body    string
		symlink bool
	}{
		"alice-tpls-abc123/README.md":               {body: "ROOT_README"},
		"alice-tpls-abc123/.git/HEAD":               {body: "should-be-stripped"},
		"alice-tpls-abc123/kits/go/main.go":         {body: "package main"},
		"alice-tpls-abc123/kits/go/sub/config.json": {body: `{"ok":true}`},
		"alice-tpls-abc123/kits/docs/index.md":      {body: "# Docs"},
	})
	zipSlip := buildZipBytes(t, map[string]struct {
		body    string
		symlink bool
	}{
		"alice-evil-111/../../evil.txt": {body: "pwn"},
	})
	zipSymlink := buildZipBytes(t, map[string]struct {
		body    string
		symlink bool
	}{
		"alice-sym-111/link.txt": {body: "/etc/passwd", symlink: true},
	})

	var zipRequests atomic.Int32
	var codeloadGotAuth atomic.Bool

	codeload := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			codeloadGotAuth.Store(true)
		}
		_, _ = w.Write(goodZip)
	}))
	defer codeload.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/alice/tpls/zipball/main":
			zipRequests.Add(1)
			http.Redirect(w, r, codeload.URL+"/archive.zip", http.StatusFound)
		case "/repos/alice/evil/zipball":
			_, _ = w.Write(zipSlip)
		case "/repos/alice/sym/zipball":
			_, _ = w.Write(zipSymlink)
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	cfg := model.DefaultConfig()
	cfg.GitHubAPIBase = apiSrv.URL
	fetcher := github.NewHTTPFetcher(staticResolver{github.TokenInfo{Token: "secret-tok", Source: github.AuthSourceGHCLI}})

	// Extract two different subpaths from SAME (repo, ref) -> only 1 zipball HTTP request!
	stageGo := t.TempDir()
	resGo, err := fetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "go-kit", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir,
		Repo: "alice/tpls", Ref: "main", SubPath: "kits/go",
	}, cfg, stageGo)
	if err != nil {
		t.Fatalf("StageEntry kits/go failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resGo.LocalPath, "main.go")); err != nil {
		t.Fatalf("missing extracted main.go: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resGo.LocalPath, "sub", "config.json")); err != nil {
		t.Fatalf("missing extracted sub/config.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resGo.LocalPath, "README.md")); !os.IsNotExist(err) {
		t.Fatalf("subpath extraction leaked unrelated README.md")
	}

	// Second subpath reuses cached zipball in same fetcher session.
	stageDocs := t.TempDir()
	resDocs, err := fetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "docs-kit", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir,
		Repo: "alice/tpls", Ref: "main", SubPath: "kits/docs",
	}, cfg, stageDocs)
	if err != nil {
		t.Fatalf("StageEntry kits/docs failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resDocs.LocalPath, "index.md")); err != nil {
		t.Fatalf("missing extracted index.md: %v", err)
	}
	if zipRequests.Load() != 1 {
		t.Fatalf("expected 1 zipball request via session cache, got %d", zipRequests.Load())
	}
	if codeloadGotAuth.Load() {
		t.Fatalf("Authorization header leaked across cross-host redirect!")
	}

	// Whole repo extraction strips .git cleanly.
	stageAll := t.TempDir()
	resAll, err := fetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "whole", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir,
		Repo: "alice/tpls", Ref: "main",
	}, cfg, stageAll)
	if err != nil {
		t.Fatalf("StageEntry whole repo failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(resAll.LocalPath, ".git")); !os.IsNotExist(err) {
		t.Fatalf("whole repo extraction must strip .git")
	}

	// Missing subPath -> SOURCE_NOT_FOUND.
	_, err = fetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "missing", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir,
		Repo: "alice/tpls", Ref: "main", SubPath: "does/not/exist",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "SOURCE_NOT_FOUND" {
		t.Fatalf("expected SOURCE_NOT_FOUND for missing subPath, got %v", err)
	}

	// Zip-slip and symlink archives rejected with SOURCE_INVALID.
	_, err = fetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "evil", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir, Repo: "alice/evil",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "SOURCE_INVALID" {
		t.Fatalf("expected SOURCE_INVALID on zip-slip, got %v", err)
	}
	_, err = fetcher.StageEntry(context.Background(), model.SourceEntry{
		ID: "sym", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir, Repo: "alice/sym",
	}, cfg, t.TempDir())
	if err == nil || exitcode.FromError(err).Code != "SOURCE_INVALID" {
		t.Fatalf("expected SOURCE_INVALID on zip symlink, got %v", err)
	}
}
