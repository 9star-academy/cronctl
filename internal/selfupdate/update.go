package selfupdate

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const DefaultRepoURL = "https://github.com/9star-academy/cronctl"

// Options controls self-update behavior (injectable for tests).
type Options struct {
	CurrentVersion string
	RepoURL        string
	GOOS           string
	GOARCH         string
	BinaryPath     string
	Client         *http.Client
	Out            io.Writer
}

// Run checks for a newer formal Release and atomically replaces the current binary after SHA-256 verification.
func Run(ctx context.Context, opts Options) error {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	if goos != "linux" {
		return fmt.Errorf("自更新仅支持 Linux，当前系统为 %s", goos)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return fmt.Errorf("不支持的 CPU 架构: %s", goarch)
	}
	repo := strings.TrimRight(opts.RepoURL, "/")
	if repo == "" {
		repo = strings.TrimRight(os.Getenv("CRONCTL_REPO_URL"), "/")
	}
	if repo == "" {
		repo = DefaultRepoURL
	}
	if !strings.HasPrefix(repo, "https://") {
		return fmt.Errorf("仓库地址必须使用 https://: %s", repo)
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	out := opts.Out
	if out == nil {
		out = io.Discard
	}

	latest, err := resolveLatestTag(ctx, client, repo)
	if err != nil {
		return err
	}
	if opts.CurrentVersion != "" && opts.CurrentVersion != "dev" && compareSemver(opts.CurrentVersion, latest) >= 0 {
		fmt.Fprintf(out, "当前已是最新版本 (%s)\n", opts.CurrentVersion)
		return nil
	}

	archiveName := fmt.Sprintf("cronctl_%s_%s.tar.gz", goos, goarch)
	base := fmt.Sprintf("%s/releases/download/%s", repo, latest)

	fmt.Fprintf(out, "发现新版本 %s，正在下载 %s...\n", latest, archiveName)
	archiveBytes, err := httpGetBytes(ctx, client, base+"/"+archiveName, 64<<20)
	if err != nil {
		return fmt.Errorf("下载发布包失败: %w", err)
	}
	checksumBytes, err := httpGetBytes(ctx, client, base+"/checksums.txt", 1<<20)
	if err != nil {
		return fmt.Errorf("下载校验文件失败: %w", err)
	}

	expectedHash, err := lookupChecksum(checksumBytes, archiveName)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(archiveBytes)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		return fmt.Errorf("SHA-256 校验失败: 预期 %s，实际 %s", expectedHash, actualHash)
	}

	binData, err := extractBinary(archiveBytes, "cronctl")
	if err != nil {
		return err
	}

	binPath := opts.BinaryPath
	if binPath == "" {
		binPath, err = os.Executable()
		if err != nil {
			return err
		}
	}
	if err := atomicReplace(binPath, binData); err != nil {
		return err
	}
	fmt.Fprintf(out, "✓ 已更新 cronctl 至 %s (%s)\n", latest, binPath)
	return nil
}

func resolveLatestTag(ctx context.Context, client *http.Client, repo string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("查询最新版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("查询最新版本返回 HTTP %d", resp.StatusCode)
	}
	finalURL := resp.Request.URL.String()
	const marker = "/releases/tag/"
	idx := strings.LastIndex(finalURL, marker)
	if idx < 0 {
		return "", fmt.Errorf("仓库尚未发布正式 Release: %s", finalURL)
	}
	tag := finalURL[idx+len(marker):]
	if _, _, _, ok := parseSemver(tag); !ok {
		return "", fmt.Errorf("无法解析正式版本号: %q", tag)
	}
	return tag, nil
}

func httpGetBytes(ctx context.Context, client *http.Client, u string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d (%s)", resp.StatusCode, u)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func lookupChecksum(data []byte, filename string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[1] == filename && len(fields[0]) == 64 {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksums.txt 中未找到 %s 的 SHA-256 校验项", filename)
}

func extractBinary(gzData []byte, member string) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, fmt.Errorf("解压 gzip 失败: %w", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取 tar 失败: %w", err)
		}
		if filepath.Base(hdr.Name) == member && hdr.Typeflag == tar.TypeReg {
			data, err := io.ReadAll(io.LimitReader(tr, 64<<20))
			if err != nil {
				return nil, err
			}
			if len(data) == 0 {
				return nil, fmt.Errorf("发布包中的 %s 为空", member)
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("发布包中未找到 %s", member)
}

func atomicReplace(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".cronctl-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func parseSemver(v string) (int, int, int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return 0, 0, 0, false
	}
	return maj, min, pat, true
}

func compareSemver(a, b string) int {
	a1, a2, a3, okA := parseSemver(a)
	b1, b2, b3, okB := parseSemver(b)
	if !okA || !okB {
		return strings.Compare(a, b)
	}
	if a1 != b1 {
		if a1 < b1 {
			return -1
		}
		return 1
	}
	if a2 != b2 {
		if a2 < b2 {
			return -1
		}
		return 1
	}
	if a3 < b3 {
		return -1
	}
	if a3 > b3 {
		return 1
	}
	return 0
}
