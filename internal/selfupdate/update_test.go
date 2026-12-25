package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func makeTarGz(t *testing.T, name string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSelfUpdateVerifiedReplace(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho v0.2.0\n")
	archive := makeTarGz(t, "cronctl", newBin)
	sum := sha256.Sum256(archive)
	checksums := hex.EncodeToString(sum[:]) + "  cronctl_linux_amd64.tar.gz\n"

	client := &http.Client{
		Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/9star-academy/cronctl/releases/latest":
				finalURL, _ := url.Parse("https://github.com/9star-academy/cronctl/releases/tag/v0.2.0")
				reqCopy := r.Clone(r.Context())
				reqCopy.URL = finalURL
				return &http.Response{
					StatusCode: http.StatusOK,
					Request:    reqCopy,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     make(http.Header),
				}, nil
			case "/9star-academy/cronctl/releases/download/v0.2.0/cronctl_linux_amd64.tar.gz":
				return &http.Response{
					StatusCode: http.StatusOK,
					Request:    r,
					Body:       io.NopCloser(bytes.NewReader(archive)),
					Header:     make(http.Header),
				}, nil
			case "/9star-academy/cronctl/releases/download/v0.2.0/checksums.txt":
				return &http.Response{
					StatusCode: http.StatusOK,
					Request:    r,
					Body:       io.NopCloser(bytes.NewReader([]byte(checksums))),
					Header:     make(http.Header),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Request:    r,
					Body:       io.NopCloser(bytes.NewReader(nil)),
				}, nil
			}
		}),
	}

	target := filepath.Join(t.TempDir(), "cronctl")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Run(context.Background(), Options{
		CurrentVersion: "v0.1.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		BinaryPath:     target,
		Client:         client,
		Out:            &out,
	})
	if err != nil {
		t.Fatalf("Run update: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(newBin) {
		t.Fatalf("binary not updated: got=%q err=%v", got, err)
	}
}
