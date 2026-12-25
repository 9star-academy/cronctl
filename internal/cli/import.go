package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/9star-academy/cronctl/internal/model"
	"github.com/9star-academy/cronctl/internal/schedule"
)

type parsedCrontabEntry struct {
	Name       string
	RawSched   string
	OnCalendar string
	Command    string
}

func (a *App) cmdImportCrontab(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("import-crontab", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var (
		filePath  string
		userName  string
		dryRun    bool
		notifyChs stringListFlag
	)
	fs.StringVar(&filePath, "file", "", "从指定 crontab 文件读取（留空则读取当前用户的 crontab -l）")
	fs.StringVar(&userName, "user", "", "为导入的任务指定运行用户")
	fs.Var(&notifyChs, "notify", "为所有导入的任务绑定告警通知渠道")
	fs.BoolVar(&dryRun, "dry-run", false, "仅预览可导入的任务，不写入系统")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var raw string
	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("读取 crontab 文件失败: %w", err)
		}
		raw = string(data)
	} else {
		out, err := exec.CommandContext(ctx, "crontab", "-l").CombinedOutput()
		if err != nil {
			return fmt.Errorf("读取 crontab -l 失败: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		raw = string(out)
	}

	entries, skipped := parseCrontabLines(raw)
	p := a.ui()
	if len(entries) == 0 {
		fmt.Fprintln(a.Stdout, p.Paint("未发现可导入的定时任务条目。", p.Dim))
		return nil
	}

	if dryRun {
		fmt.Fprintf(a.Stdout, "发现 %d 条可导入任务（跳过 %d 条不支持或注释行）：\n", len(entries), skipped)
		for _, e := range entries {
			fmt.Fprintf(a.Stdout, "  %s  %-22s  →  %s\n",
				p.Paint(e.Name, p.Bold),
				p.Paint(e.OnCalendar, p.Dim),
				e.Command,
			)
		}
		fmt.Fprintln(a.Stdout, p.Paint("去掉 --dry-run 即可正式导入并启用 systemd timer。", p.Dim))
		return nil
	}

	for _, ch := range notifyChs {
		if _, err := a.Store.GetNotifier(ch); err != nil {
			return fmt.Errorf("未找到通知渠道 %q", ch)
		}
	}

	imported := 0
	for _, e := range entries {
		now := time.Now().UTC()
		job := model.Job{
			Name:        e.Name,
			ScheduleRaw: e.RawSched,
			OnCalendar:  e.OnCalendar,
			Command:     e.Command,
			User:        userName,
			TimeoutSec:  600,
			Persistent:  true,
			Notify:      []string(notifyChs),
			NotifyOn:    model.NotifyOnFail,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := a.Store.SaveJob(job); err != nil {
			return err
		}
		if err := a.Systemd.Install(ctx, job); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "%s 导入 %s (%s)\n", p.Paint("✓", p.OK), p.Paint(job.Name, p.Bold), job.OnCalendar)
		imported++
	}
	fmt.Fprintf(a.Stdout, "\n共导入 %d 条定时任务（跳过 %d 条）。\n", imported, skipped)
	return nil
}

func parseCrontabLines(raw string) ([]parsedCrontabEntry, int) {
	var out []parsedCrontabEntry
	skipped := 0
	usedNames := map[string]int{}

	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Skip environment variable assignments like PATH=... or SHELL=...
		if !strings.HasPrefix(line, "@") && !strings.HasPrefix(line, "*") && (line[0] < '0' || line[0] > '9') {
			if strings.Contains(strings.Fields(line)[0], "=") {
				skipped++
				continue
			}
		}

		var (
			onCal    string
			rawSched string
			cmdStr   string
			err      error
		)
		fields := strings.Fields(line)
		if strings.HasPrefix(fields[0], "@") {
			if len(fields) < 2 {
				skipped++
				continue
			}
			macro := strings.TrimPrefix(strings.ToLower(fields[0]), "@")
			switch macro {
			case "hourly", "daily", "weekly", "monthly":
				onCal, err = schedule.ParseEvery(macro)
				rawSched = "every " + macro
			case "midnight":
				onCal, err = schedule.ParseEvery("daily")
				rawSched = "every daily"
			default:
				skipped++
				continue
			}
			cmdStr = strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		} else {
			if len(fields) < 6 {
				skipped++
				continue
			}
			expr := strings.Join(fields[:5], " ")
			onCal, err = schedule.ParseCron(expr)
			rawSched = "cron " + expr
			// Preserve original spacing of the command after the 5th field.
			rest := line
			for k := 0; k < 5; k++ {
				rest = strings.TrimSpace(strings.TrimPrefix(rest, fields[k]))
			}
			cmdStr = rest
		}
		if err != nil || cmdStr == "" {
			skipped++
			continue
		}

		base := deriveJobName(cmdStr, len(out)+1)
		usedNames[base]++
		name := base
		if usedNames[base] > 1 {
			name = fmt.Sprintf("%s-%d", base, usedNames[base])
		}
		out = append(out, parsedCrontabEntry{
			Name:       name,
			RawSched:   rawSched,
			OnCalendar: onCal,
			Command:    cmdStr,
		})
	}
	return out, skipped
}

func deriveJobName(cmdStr string, seq int) string {
	fields := strings.Fields(cmdStr)
	if len(fields) == 0 {
		return fmt.Sprintf("cron-%d", seq)
	}
	token := filepath.Base(fields[0])
	if token == "bash" || token == "sh" || token == "python3" || token == "python" || token == "sudo" {
		if len(fields) > 1 && !strings.HasPrefix(fields[1], "-") {
			token = filepath.Base(fields[1])
		}
	}
	token = strings.TrimSuffix(token, filepath.Ext(token))
	var b strings.Builder
	for _, r := range strings.ToLower(token) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	res := strings.Trim(b.String(), "-_")
	if res == "" || model.ValidateName(res) != nil {
		return fmt.Sprintf("cron-%d", seq)
	}
	return res
}
