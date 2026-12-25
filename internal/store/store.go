package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/9star-academy/cronctl/internal/model"
)

const (
	DefaultConfigDir  = "/etc/cronctl"
	DefaultHistoryDir = "/var/lib/cronctl/history"
	MaxHistoryEntries = 100
)

var (
	ErrNotFound = errors.New("not found")
)

// Store persists jobs, notification channels, and execution history on disk.
type Store struct {
	ConfigDir  string
	HistoryDir string
}

// New creates a Store rooted at configDir and historyDir.
func New(configDir, historyDir string) *Store {
	if configDir == "" {
		configDir = DefaultConfigDir
	}
	if historyDir == "" {
		historyDir = DefaultHistoryDir
	}
	return &Store{
		ConfigDir:  configDir,
		HistoryDir: historyDir,
	}
}

func (s *Store) jobsDir() string {
	return filepath.Join(s.ConfigDir, "jobs")
}

func (s *Store) jobPath(name string) string {
	return filepath.Join(s.jobsDir(), name+".json")
}

func (s *Store) notifiersPath() string {
	return filepath.Join(s.ConfigDir, "notifiers.json")
}

func (s *Store) historyPath(name string) string {
	return filepath.Join(s.HistoryDir, name+".jsonl")
}

// SaveJob writes a job atomically.
func (s *Store) SaveJob(job model.Job) error {
	if err := model.ValidateName(job.Name); err != nil {
		return err
	}
	if err := os.MkdirAll(s.jobsDir(), 0o755); err != nil {
		return fmt.Errorf("创建任务目录失败: %w", err)
	}
	data, err := json.MarshalIndent(job, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(s.jobPath(job.Name), data, 0o644)
}

// GetJob loads a single job by name.
func (s *Store) GetJob(name string) (model.Job, error) {
	if err := model.ValidateName(name); err != nil {
		return model.Job{}, err
	}
	data, err := os.ReadFile(s.jobPath(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return model.Job{}, fmt.Errorf("任务 %q 不存在: %w", name, ErrNotFound)
		}
		return model.Job{}, err
	}
	var job model.Job
	if err := json.Unmarshal(data, &job); err != nil {
		return model.Job{}, fmt.Errorf("解析任务 %q 配置失败: %w", name, err)
	}
	return job, nil
}

// ListJobs returns all saved jobs sorted by name.
func (s *Store) ListJobs() ([]model.Job, error) {
	entries, err := os.ReadDir(s.jobsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	jobs := make([]model.Job, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.jobsDir(), e.Name()))
		if err != nil {
			return nil, err
		}
		var job model.Job
		if err := json.Unmarshal(data, &job); err != nil {
			return nil, fmt.Errorf("解析任务文件 %s 失败: %w", e.Name(), err)
		}
		jobs = append(jobs, job)
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Name < jobs[j].Name })
	return jobs, nil
}

// DeleteJob removes a job config file.
func (s *Store) DeleteJob(name string) error {
	if err := model.ValidateName(name); err != nil {
		return err
	}
	err := os.Remove(s.jobPath(name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DeleteHistory removes a job's execution history file.
func (s *Store) DeleteHistory(name string) error {
	if err := model.ValidateName(name); err != nil {
		return err
	}
	err := os.Remove(s.historyPath(name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ListNotifiers loads all configured notification channels.
func (s *Store) ListNotifiers() ([]model.Notifier, error) {
	m, err := s.loadNotifiersMap()
	if err != nil {
		return nil, err
	}
	out := make([]model.Notifier, 0, len(m))
	for _, n := range m {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// GetNotifier loads one notification channel by name.
func (s *Store) GetNotifier(name string) (model.Notifier, error) {
	m, err := s.loadNotifiersMap()
	if err != nil {
		return model.Notifier{}, err
	}
	n, ok := m[name]
	if !ok {
		return model.Notifier{}, fmt.Errorf("通知渠道 %q 不存在: %w", name, ErrNotFound)
	}
	return n, nil
}

// SaveNotifier creates or updates a notification channel (stored with 0600 permissions).
func (s *Store) SaveNotifier(n model.Notifier) error {
	if err := model.ValidateName(n.Name); err != nil {
		return err
	}
	if err := model.ValidateNotifierType(n.Type); err != nil {
		return err
	}
	m, err := s.loadNotifiersMap()
	if err != nil {
		return err
	}
	m[n.Name] = n
	return s.saveNotifiersMap(m)
}

// DeleteNotifier removes a notification channel by name.
func (s *Store) DeleteNotifier(name string) error {
	m, err := s.loadNotifiersMap()
	if err != nil {
		return err
	}
	if _, ok := m[name]; !ok {
		return fmt.Errorf("通知渠道 %q 不存在: %w", name, ErrNotFound)
	}
	delete(m, name)
	return s.saveNotifiersMap(m)
}

func (s *Store) loadNotifiersMap() (map[string]model.Notifier, error) {
	data, err := os.ReadFile(s.notifiersPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]model.Notifier{}, nil
		}
		return nil, err
	}
	var m map[string]model.Notifier
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("解析通知配置失败: %w", err)
	}
	if m == nil {
		m = map[string]model.Notifier{}
	}
	return m, nil
}

func (s *Store) saveNotifiersMap(m map[string]model.Notifier) error {
	if err := os.MkdirAll(s.ConfigDir, 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(s.notifiersPath(), data, 0o600)
}

// AppendHistory records a run and trims old entries beyond MaxHistoryEntries.
func (s *Store) AppendHistory(rec model.RunRecord) error {
	if err := model.ValidateName(rec.JobName); err != nil {
		return err
	}
	if err := os.MkdirAll(s.HistoryDir, 0o755); err != nil {
		return fmt.Errorf("创建历史目录失败: %w", err)
	}

	records, err := s.ReadHistory(rec.JobName, 0)
	if err != nil {
		return err
	}
	records = append(records, rec)
	if len(records) > MaxHistoryEntries {
		records = records[len(records)-MaxHistoryEntries:]
	}

	var buf strings.Builder
	for _, r := range records {
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return writeFileAtomic(s.historyPath(rec.JobName), []byte(buf.String()), 0o644)
}

// ReadHistory returns up to limit most-recent run records (oldest-to-newest order).
// If limit <= 0, returns all stored records.
func (s *Store) ReadHistory(name string, limit int) ([]model.RunRecord, error) {
	if err := model.ValidateName(name); err != nil {
		return nil, err
	}
	f, err := os.Open(s.historyPath(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var records []model.RunRecord
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec model.RunRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if limit > 0 && len(records) > limit {
		records = records[len(records)-limit:]
	}
	return records, nil
}

// ConsecutiveFailures counts how many times in a row the job has failed from the most recent run backwards.
func ConsecutiveFailures(records []model.RunRecord) int {
	n := 0
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Success() {
			break
		}
		n++
	}
	return n
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".cronctl-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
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
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
