package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/9star-academy/cronctl/internal/model"
	"github.com/9star-academy/cronctl/internal/notify"
	"github.com/9star-academy/cronctl/internal/runner"
	"github.com/9star-academy/cronctl/internal/schedule"
	"github.com/9star-academy/cronctl/internal/selfupdate"
	"github.com/9star-academy/cronctl/internal/store"
	"github.com/9star-academy/cronctl/internal/systemd"
	"github.com/9star-academy/cronctl/internal/ui"
)

// App wires together CLI IO and backend services.
type App struct {
	Version    string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	BinaryPath string
	Store      *store.Store
	Systemd    *systemd.Manager
	Runner     *runner.Runner
	Sender     *notify.Sender
	Palette    *ui.Palette
}

// NewApp constructs a default App ready for production CLI execution.
func NewApp(version string, stdout, stderr io.Writer) *App {
	binPath, err := os.Executable()
	if err != nil || binPath == "" {
		binPath = "/usr/local/bin/cronctl"
	}
	return &App{
		Version:    version,
		Stdin:      os.Stdin,
		Stdout:     stdout,
		Stderr:     stderr,
		BinaryPath: binPath,
	}
}

func (a *App) ui() ui.Palette {
	if a.Palette != nil {
		return *a.Palette
	}
	return ui.ForWriter(a.Stdout)
}

func (a *App) initServices(configDir, historyDir, unitDir string) {
	if a.Store == nil {
		if configDir == "" {
			configDir = os.Getenv("CRONCTL_CONFIG_DIR")
		}
		if historyDir == "" {
			historyDir = os.Getenv("CRONCTL_HISTORY_DIR")
		}
		a.Store = store.New(configDir, historyDir)
	}
	if a.Sender == nil {
		a.Sender = notify.NewSender()
	}
	if a.Runner == nil {
		a.Runner = runner.New(a.Store, a.Sender)
	}
	if a.Systemd == nil {
		if unitDir == "" {
			unitDir = os.Getenv("CRONCTL_UNIT_DIR")
		}
		a.Systemd = systemd.NewManager(unitDir, systemd.RenderOptions{
			BinaryPath: a.BinaryPath,
			ConfigDir:  a.Store.ConfigDir,
			HistoryDir: a.Store.HistoryDir,
		})
	}
}

// Run parses args and executes the requested command. Returns a POSIX exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	var (
		configDir  string
		historyDir string
		unitDir    string
	)

	// Parse leading global flags before subcommand.
	i := 0
	for i < len(args) {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help" || arg == "help":
			a.printRootHelp()
			return 0
		case arg == "-v" || arg == "--version" || arg == "version":
			fmt.Fprintf(a.Stdout, "cronctl version %s\n", a.Version)
			return 0
		case arg == "--config-dir" && i+1 < len(args):
			configDir = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--config-dir="):
			configDir = strings.TrimPrefix(arg, "--config-dir=")
			i++
		case arg == "--history-dir" && i+1 < len(args):
			historyDir = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--history-dir="):
			historyDir = strings.TrimPrefix(arg, "--history-dir=")
			i++
		case arg == "--unit-dir" && i+1 < len(args):
			unitDir = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--unit-dir="):
			unitDir = strings.TrimPrefix(arg, "--unit-dir=")
			i++
		default:
			goto dispatch
		}
	}

dispatch:
	if i >= len(args) {
		a.initServices(configDir, historyDir, unitDir)
		if a.Stdin != nil && ui.IsTTY(a.Stdin) && ui.IsTTY(a.Stdout) {
			return a.runInteractiveMenu(ctx)
		}
		a.printRootHelp()
		return 0
	}

	a.initServices(configDir, historyDir, unitDir)
	subcmd := args[i]
	rest := args[i+1:]

	var err error
	var exitCode int
	switch subcmd {
	case "add":
		err = a.cmdAdd(ctx, rest)
	case "list", "ls":
		err = a.cmdList(ctx, rest)
	case "status":
		err = a.cmdStatus(ctx, rest)
	case "run":
		exitCode, err = a.cmdRun(ctx, rest, true)
	case "_run":
		exitCode, err = a.cmdRun(ctx, rest, false)
	case "logs":
		err = a.cmdLogs(rest)
	case "pause":
		err = a.cmdPause(ctx, rest, true)
	case "resume":
		err = a.cmdPause(ctx, rest, false)
	case "rm", "remove", "delete":
		err = a.cmdRemove(ctx, rest)
	case "notify":
		err = a.cmdNotify(ctx, rest)
	case "import-crontab":
		err = a.cmdImportCrontab(ctx, rest)
	case "update":
		err = selfupdate.Run(ctx, selfupdate.Options{
			CurrentVersion: a.Version,
			BinaryPath:     a.BinaryPath,
			Out:            a.Stdout,
		})
	default:
		fmt.Fprintf(a.Stderr, "错误: 未知命令 %q\n运行 `cronctl --help` 查看用法。\n", subcmd)
		return 2
	}

	if err != nil {
		fmt.Fprintf(a.Stderr, "错误: %v\n", err)
		if exitCode != 0 {
			return exitCode
		}
		return 1
	}
	return exitCode
}

func (a *App) printRootHelp() {
	fmt.Fprint(a.Stdout, `cronctl — 面向 Linux 的现代定时任务管家（基于 systemd timer，零守护进程）

用法:
  cronctl <命令> [参数]

任务管理:
  add <name>       添加定时任务（支持 --every 人类可读周期或 --cron 5段表达式）
  list             查看所有定时任务、下次执行时间与最近运行结果
  status <name>    查看单个任务的详细配置与最近执行摘要
  run <name>       立即在相同环境下试跑一次，直接回显输出与耗时
  logs <name>      查看任务最近执行历史与失败输出尾部
  pause <name>     暂停定时触发（停用 systemd timer）
  resume <name>    恢复定时触发（启用 systemd timer）
  rm <name>        删除定时任务及 systemd 单元
  import-crontab   从现有 crontab 一键预览并迁移任务（支持 --dry-run）
  update           检查最新正式版并自更新 cronctl

通知管理:
  notify set       配置通知渠道（bark / telegram / feishu / dingtalk / webhook）
  notify list      查看已配置的通知渠道
  notify test      发送一条测试通知验证配置
  notify rm        删除通知渠道

全局选项:
  --version, -v    查看版本号
  --help, -h       查看帮助信息

快速示例:
  cronctl notify set ops --type bark --url https://api.day.app/YOUR_KEY/
  cronctl add db-backup --every "daily 03:00" --cmd "/usr/local/bin/bakctl run" --notify ops
  cronctl add health --cron "*/5 * * * *" --timeout 30s --cmd "curl -fsS https://example.com" --notify ops
  cronctl run db-backup
  cronctl list
`)
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

type envFlag map[string]string

func (e envFlag) String() string { return "" }
func (e envFlag) Set(val string) error {
	k, v, ok := strings.Cut(val, "=")
	if !ok || strings.TrimSpace(k) == "" {
		return fmt.Errorf("环境变量格式必须为 KEY=VALUE，收到 %q", val)
	}
	e[k] = v
	return nil
}

// extractLeadingName lets users pass `<name>` before flags (e.g. `cronctl add myjob --every 5m`).
func extractLeadingName(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func (a *App) cmdAdd(ctx context.Context, args []string) error {
	name, flagArgs := extractLeadingName(args)

	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var (
		every        string
		cronExpr     string
		cmdStr       string
		userName     string
		workDir      string
		desc         string
		timeoutDur   time.Duration
		jitterDur    time.Duration
		retryCount   int
		retryDelay   time.Duration
		notifyOn     string
		noPersistent bool
		paused       bool
		dryRun       bool
		notifyChs    stringListFlag
		envs         = envFlag{}
	)
	fs.StringVar(&every, "every", "", "人类可读周期，如 5m / 1h / \"daily 03:00\" / \"weekly sun 04:00\"")
	fs.StringVar(&cronExpr, "cron", "", "标准 5 段 cron 表达式，如 \"*/5 * * * *\"")
	fs.StringVar(&cmdStr, "cmd", "", "要执行的命令（必填）")
	fs.StringVar(&userName, "user", "", "运行命令的系统用户（可选）")
	fs.StringVar(&workDir, "dir", "", "工作目录（可选）")
	fs.StringVar(&desc, "desc", "", "任务备注说明（可选）")
	fs.DurationVar(&timeoutDur, "timeout", 10*time.Minute, "单次执行超时时间，0 表示不限")
	fs.DurationVar(&jitterDur, "jitter", 0, "随机抖动延迟 RandomizedDelaySec，如 30s")
	fs.IntVar(&retryCount, "retry", 0, "失败后额外重试次数（仍失败才推送告警）")
	fs.DurationVar(&retryDelay, "retry-delay", 5*time.Second, "失败重试等待间隔")
	fs.Var(&notifyChs, "notify", "通知渠道名称（可重复或逗号分隔）")
	fs.StringVar(&notifyOn, "notify-on", model.NotifyOnFail, "通知策略: fail | always | never")
	fs.Var(envs, "env", "注入环境变量 KEY=VALUE（可重复）")
	fs.BoolVar(&noPersistent, "no-persistent", false, "关机错过的调度不补跑（默认开启 Persistent=true）")
	fs.BoolVar(&paused, "paused", false, "创建后暂不启动定时触发")
	fs.BoolVar(&dryRun, "dry-run", false, "仅预览生成的 systemd unit 文件，不写入系统")

	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return errors.New("用法: cronctl add <name> --every <周期>|--cron <表达式> --cmd <命令>")
	}
	if err := model.ValidateName(name); err != nil {
		return err
	}
	if strings.TrimSpace(cmdStr) == "" {
		return errors.New("必须通过 --cmd 指定要执行的命令")
	}
	if (every == "" && cronExpr == "") || (every != "" && cronExpr != "") {
		return errors.New("必须在 --every 和 --cron 中二选一")
	}
	if err := model.ValidateNotifyOn(notifyOn); err != nil {
		return err
	}
	if timeoutDur < 0 {
		return errors.New("--timeout 不能为负数")
	}
	if jitterDur < 0 {
		return errors.New("--jitter 不能为负数")
	}
	if retryCount < 0 {
		return errors.New("--retry 不能为负数")
	}
	if retryDelay < 0 {
		return errors.New("--retry-delay 不能为负数")
	}

	var (
		onCalendar  string
		scheduleRaw string
		err         error
	)
	if every != "" {
		onCalendar, err = schedule.ParseEvery(every)
		scheduleRaw = "every " + every
	} else {
		onCalendar, err = schedule.ParseCron(cronExpr)
		scheduleRaw = "cron " + cronExpr
	}
	if err != nil {
		return err
	}

	// Verify referenced notification channels exist (unless dry-run with none configured).
	if !dryRun {
		for _, ch := range notifyChs {
			if _, err := a.Store.GetNotifier(ch); err != nil {
				return fmt.Errorf("未找到通知渠道 %q，请先运行 `cronctl notify set %s ...`", ch, ch)
			}
		}
	}

	now := time.Now().UTC()
	createdAt := now
	if existing, err := a.Store.GetJob(name); err == nil {
		createdAt = existing.CreatedAt
	}

	job := model.Job{
		Name:          name,
		Description:   desc,
		ScheduleRaw:   scheduleRaw,
		OnCalendar:    onCalendar,
		Command:       cmdStr,
		User:          userName,
		WorkDir:       workDir,
		Env:           map[string]string(envs),
		TimeoutSec:    int(timeoutDur / time.Second),
		JitterSec:     int(jitterDur / time.Second),
		Retry:         retryCount,
		RetryDelaySec: int(retryDelay / time.Second),
		Persistent:    !noPersistent,
		Notify:        []string(notifyChs),
		NotifyOn:      notifyOn,
		Paused:        paused,
		CreatedAt:     createdAt,
		UpdatedAt:     now,
	}

	if dryRun {
		fmt.Fprintf(a.Stdout, "=== %s.service ===\n%s\n=== %s.timer ===\n%s",
			job.UnitBase(),
			systemd.RenderService(job, a.Systemd.RenderOpts),
			job.UnitBase(),
			systemd.RenderTimer(job),
		)
		return nil
	}

	if err := a.Store.SaveJob(job); err != nil {
		return err
	}
	if err := a.Systemd.Install(ctx, job); err != nil {
		return fmt.Errorf("已保存任务配置，但安装 systemd 单元失败: %w", err)
	}

	p := a.ui()
	stateLabel := "已启用"
	if job.Paused {
		stateLabel = "已创建（暂停状态）"
	}
	fmt.Fprintf(a.Stdout, "%s 任务 %s %s\n", p.Paint("✓", p.OK), p.Paint(job.Name, p.Bold), stateLabel)
	fmt.Fprintf(a.Stdout, "  %s %s  (%s)\n", p.Paint("调度:", p.Dim), job.ScheduleRaw, job.OnCalendar)
	fmt.Fprintf(a.Stdout, "  %s %s\n", p.Paint("命令:", p.Dim), job.Command)
	if len(job.Notify) > 0 {
		fmt.Fprintf(a.Stdout, "  %s %s (%s)\n", p.Paint("通知:", p.Dim), strings.Join(job.Notify, ","), job.NotifyOn)
	}
	fmt.Fprintf(a.Stdout, "  %s cronctl run %s\n", p.Paint("试跑:", p.Dim), job.Name)
	return nil
}

type jobListItem struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Schedule   string `json:"schedule"`
	OnCalendar string `json:"on_calendar"`
	Cadence    string `json:"cadence"`
	NextRun    string `json:"next_run"`
	LastRun    string `json:"last_run"`
	LastResult string `json:"last_result"`
	FailStreak int    `json:"fail_streak"`
	Notify     string `json:"notify"`
	history    []model.RunRecord
}

func (a *App) cmdList(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(args); err != nil {
		return err
	}

	jobs, err := a.Store.ListJobs()
	if err != nil {
		return err
	}

	items := make([]jobListItem, 0, len(jobs))
	for _, job := range jobs {
		history, _ := a.Store.ReadHistory(job.Name, 20)
		timerInfo := a.Systemd.QueryTimer(ctx, job)

		status := "active"
		if job.Paused {
			status = "paused"
		} else if timerInfo.ActiveState != "" && timerInfo.ActiveState != "active" && timerInfo.ActiveState != "waiting" {
			status = timerInfo.ActiveState
		}

		nextRun := "-"
		if !job.Paused && timerInfo.NextTrigger != "" {
			nextRun = timerInfo.NextTrigger
		}

		lastRun := "-"
		lastResult := "-"
		if len(history) > 0 {
			last := history[len(history)-1]
			lastRun = last.StartedAt.Local().Format("01-02 15:04:05")
			lastResult = formatResult(last)
		}

		notifyLabel := "-"
		if len(job.Notify) > 0 {
			notifyLabel = strings.Join(job.Notify, ",")
		}

		items = append(items, jobListItem{
			Name:       job.Name,
			Status:     status,
			Schedule:   job.ScheduleRaw,
			OnCalendar: job.OnCalendar,
			Cadence:    ui.CadencePlain(history),
			NextRun:    nextRun,
			LastRun:    lastRun,
			LastResult: lastResult,
			FailStreak: store.ConsecutiveFailures(history),
			Notify:     notifyLabel,
			history:    history,
		})
	}

	if asJSON {
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}

	p := a.ui()
	if len(items) == 0 {
		fmt.Fprintln(a.Stdout, p.Paint("暂无定时任务。使用 `cronctl add <name> --every \"daily 03:00\" --cmd \"...\"` 创建第一个任务。", p.Dim))
		return nil
	}

	tw := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
		p.Paint("TASK", p.Dim),
		p.Paint("STATUS", p.Dim),
		p.Paint("SCHEDULE", p.Dim),
		p.Paint("LAST 7", p.Dim),
		p.Paint("RESULT", p.Dim),
		p.Paint("NOTIFY", p.Dim),
		p.Paint("NEXT", p.Dim),
	)
	for _, it := range items {
		nameCol := it.Name
		statusCol := it.Status
		resCol := it.LastResult
		if it.Status == "paused" {
			nameCol = p.Paint(it.Name, p.Dim)
			statusCol = p.Paint("paused", p.Warn)
			resCol = p.Paint(it.LastResult, p.Dim)
		} else if it.FailStreak > 0 {
			nameCol = p.Paint(it.Name, p.Bold)
			statusCol = p.Paint("alert", p.Err)
			resCol = p.Paint(it.LastResult, p.Err)
		} else {
			statusCol = p.Paint("active", p.OK)
			if strings.HasPrefix(it.LastResult, "OK") {
				resCol = p.Paint(it.LastResult, p.OK)
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			nameCol,
			statusCol,
			p.Paint(it.Schedule, p.Dim),
			p.Cadence(it.history),
			resCol,
			p.Paint(it.Notify, p.Dim),
			p.Paint(it.NextRun, p.Dim),
		)
	}
	return tw.Flush()
}

func (a *App) cmdStatus(ctx context.Context, args []string) error {
	name, flagArgs := extractLeadingName(args)
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return errors.New("用法: cronctl status <name>")
	}

	job, err := a.Store.GetJob(name)
	if err != nil {
		return err
	}
	history, _ := a.Store.ReadHistory(name, 5)
	timerInfo := a.Systemd.QueryTimer(ctx, job)

	if asJSON {
		payload := map[string]any{
			"job":         job,
			"timer":       timerInfo,
			"recent_runs": history,
			"fail_streak": store.ConsecutiveFailures(history),
		}
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	state := "active"
	if job.Paused {
		state = "paused"
	} else if timerInfo.ActiveState != "" {
		state = timerInfo.ActiveState
	}

	fmt.Fprintf(a.Stdout, "任务名称: %s\n", job.Name)
	if job.Description != "" {
		fmt.Fprintf(a.Stdout, "备注说明: %s\n", job.Description)
	}
	fmt.Fprintf(a.Stdout, "当前状态: %s\n", state)
	fmt.Fprintf(a.Stdout, "调度规则: %s (OnCalendar=%s)\n", job.ScheduleRaw, job.OnCalendar)
	if timerInfo.NextTrigger != "" {
		fmt.Fprintf(a.Stdout, "下次执行: %s\n", timerInfo.NextTrigger)
	}
	fmt.Fprintf(a.Stdout, "执行命令: %s\n", job.Command)
	if job.User != "" {
		fmt.Fprintf(a.Stdout, "运行用户: %s\n", job.User)
	}
	if job.WorkDir != "" {
		fmt.Fprintf(a.Stdout, "工作目录: %s\n", job.WorkDir)
	}
	fmt.Fprintf(a.Stdout, "超时设置: %ds\n", job.TimeoutSec)
	if len(job.Notify) > 0 {
		fmt.Fprintf(a.Stdout, "失败告警: %s (策略: %s)\n", strings.Join(job.Notify, ","), job.NotifyOn)
	}

	fmt.Fprintf(a.Stdout, "\n最近 %d 次执行:\n", len(history))
	if len(history) == 0 {
		fmt.Fprintln(a.Stdout, "  暂无执行记录")
		return nil
	}
	for i := len(history) - 1; i >= 0; i-- {
		r := history[i]
		mode := "timer"
		if r.Manual {
			mode = "manual"
		}
		fmt.Fprintf(a.Stdout, "  - %s  %-14s  [%s]\n",
			r.StartedAt.Local().Format("2006-01-02 15:04:05"),
			formatResult(r),
			mode,
		)
	}
	return nil
}

func (a *App) cmdRun(ctx context.Context, args []string, manual bool) (int, error) {
	name, flagArgs := extractLeadingName(args)
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var sendNotify bool
	if manual {
		fs.BoolVar(&sendNotify, "notify", false, "手动试跑时也按任务策略触发通知（默认仅定时触发时通知）")
	} else {
		sendNotify = true
	}
	if err := fs.Parse(flagArgs); err != nil {
		return 2, err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return 2, errors.New("用法: cronctl run <name>")
	}

	job, err := a.Store.GetJob(name)
	if err != nil {
		return 1, err
	}

	p := a.ui()
	opts := runner.Options{
		Manual:     manual,
		SendNotify: sendNotify,
	}
	if manual {
		opts.StreamOutput = a.Stdout
		fmt.Fprintf(a.Stdout, "%s\n", p.Paint(fmt.Sprintf("命令：%s (timeout=%ds)", job.Command, job.TimeoutSec), p.Dim))
	}

	rec, err := a.Runner.Execute(ctx, job, opts)
	if err != nil {
		return 1, err
	}

	if manual {
		resLabel := p.Paint("✓ 成功", p.OK)
		if rec.TimedOut {
			resLabel = p.Paint("◔ 超时", p.Warn)
		} else if rec.ExitCode != 0 {
			resLabel = p.Paint("× 失败", p.Err)
		}
		fmt.Fprintf(a.Stdout, "\n%s  %s", resLabel, formatResult(rec))
		if rec.NotifyStatus != "" {
			fmt.Fprintf(a.Stdout, "  |  通知: %s", rec.NotifyStatus)
			if rec.NotifyError != "" {
				fmt.Fprintf(a.Stdout, " (%s)", rec.NotifyError)
			}
		}
		fmt.Fprintln(a.Stdout)
	} else if rec.NotifyError != "" {
		fmt.Fprintf(a.Stderr, "通知发送告警: %s\n", rec.NotifyError)
	}

	return rec.ExitCode, nil
}

func (a *App) cmdLogs(args []string) error {
	name, flagArgs := extractLeadingName(args)
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var (
		last   int
		full   bool
		asJSON bool
	)
	fs.IntVar(&last, "last", 5, "显示最近 N 次执行记录")
	fs.BoolVar(&full, "full", false, "展开每次执行的完整输出尾部")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return errors.New("用法: cronctl logs <name> [--last 5] [--full]")
	}

	if _, err := a.Store.GetJob(name); err != nil {
		return err
	}
	records, err := a.Store.ReadHistory(name, last)
	if err != nil {
		return err
	}

	if asJSON {
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(records)
	}

	if len(records) == 0 {
		fmt.Fprintf(a.Stdout, "任务 %s 暂无执行记录。\n", name)
		return nil
	}

	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		mode := "timer"
		if r.Manual {
			mode = "manual"
		}
		notifyInfo := ""
		if r.NotifyStatus != "" {
			notifyInfo = "  notify=" + r.NotifyStatus
		}
		fmt.Fprintf(a.Stdout, "[%s] %-14s  (%s)%s\n",
			r.StartedAt.Local().Format("2006-01-02 15:04:05"),
			formatResult(r),
			mode,
			notifyInfo,
		)
		if r.NotifyError != "" {
			fmt.Fprintf(a.Stdout, "  notify_error: %s\n", r.NotifyError)
		}
		if r.OutputTail != "" {
			if full || !r.Success() {
				for _, line := range strings.Split(r.OutputTail, "\n") {
					fmt.Fprintf(a.Stdout, "  | %s\n", line)
				}
			} else {
				firstLine, _, _ := strings.Cut(r.OutputTail, "\n")
				fmt.Fprintf(a.Stdout, "  | %s\n", firstLine)
			}
		}
	}
	return nil
}

func (a *App) cmdPause(ctx context.Context, args []string, pause bool) error {
	if len(args) < 1 {
		if pause {
			return errors.New("用法: cronctl pause <name>")
		}
		return errors.New("用法: cronctl resume <name>")
	}
	name := args[0]
	job, err := a.Store.GetJob(name)
	if err != nil {
		return err
	}
	job.Paused = pause
	job.UpdatedAt = time.Now().UTC()
	if err := a.Store.SaveJob(job); err != nil {
		return err
	}
	if pause {
		if err := a.Systemd.Pause(ctx, job); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "⏸️  已暂停任务 %s\n", job.Name)
	} else {
		if err := a.Systemd.Resume(ctx, job); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "▶️  已恢复任务 %s\n", job.Name)
	}
	return nil
}

func (a *App) cmdRemove(ctx context.Context, args []string) error {
	name, flagArgs := extractLeadingName(args)
	fs := flag.NewFlagSet("rm", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var purgeLogs bool
	fs.BoolVar(&purgeLogs, "purge-logs", false, "同时删除执行历史记录")
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return errors.New("用法: cronctl rm <name> [--purge-logs]")
	}

	job, err := a.Store.GetJob(name)
	if err != nil {
		return err
	}
	if err := a.Systemd.Remove(ctx, job); err != nil {
		return err
	}
	if err := a.Store.DeleteJob(name); err != nil {
		return err
	}
	if purgeLogs {
		if err := a.Store.DeleteHistory(name); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.Stdout, "🗑️  已删除任务 %s\n", name)
	return nil
}

func (a *App) cmdNotify(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(a.Stdout, `用法:
  cronctl notify set <name> --type <bark|telegram|feishu|dingtalk|webhook> --url <URL> [--chat-id <ID>]
  cronctl notify list
  cronctl notify test <name>
  cronctl notify rm <name>
`)
		return nil
	}

	sub := args[0]
	rest := args[1:]
	switch sub {
	case "set":
		name, flagArgs := extractLeadingName(rest)
		fs := flag.NewFlagSet("notify set", flag.ContinueOnError)
		fs.SetOutput(a.Stderr)
		var (
			typ    string
			rawURL string
			chatID string
		)
		fs.StringVar(&typ, "type", "", "渠道类型: bark | telegram | feishu | dingtalk | webhook")
		fs.StringVar(&rawURL, "url", "", "通知 Webhook / API 地址")
		fs.StringVar(&chatID, "chat-id", "", "Telegram chat_id（仅 telegram 渠道需要）")
		if err := fs.Parse(flagArgs); err != nil {
			return err
		}
		if name == "" && fs.NArg() > 0 {
			name = fs.Arg(0)
		}
		if name == "" || typ == "" || rawURL == "" {
			return errors.New("用法: cronctl notify set <name> --type <bark|telegram|feishu|dingtalk|webhook> --url <URL> [--chat-id <ID>]")
		}
		if err := model.ValidateName(name); err != nil {
			return err
		}
		if err := model.ValidateNotifierType(typ); err != nil {
			return err
		}
		if err := notify.ValidateURL(rawURL); err != nil {
			return err
		}
		if typ == model.NotifierTelegram && strings.TrimSpace(chatID) == "" {
			return errors.New("telegram 渠道必须提供 --chat-id")
		}

		now := time.Now().UTC()
		createdAt := now
		if existing, err := a.Store.GetNotifier(name); err == nil {
			createdAt = existing.CreatedAt
		}
		ch := model.Notifier{
			Name:      name,
			Type:      typ,
			URL:       rawURL,
			ChatID:    chatID,
			CreatedAt: createdAt,
			UpdatedAt: now,
		}
		if err := a.Store.SaveNotifier(ch); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "✅ 已保存通知渠道 %s (%s)\n   测试发送: cronctl notify test %s\n", ch.Name, ch.Type, ch.Name)
		return nil

	case "list", "ls":
		list, err := a.Store.ListNotifiers()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintln(a.Stdout, "暂无通知渠道。使用 `cronctl notify set <name> --type bark --url <URL>` 添加。")
			return nil
		}
		tw := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tTYPE\tTARGET")
		for _, n := range list {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", n.Name, n.Type, maskURL(n.URL))
		}
		return tw.Flush()

	case "test":
		if len(rest) < 1 {
			return errors.New("用法: cronctl notify test <name>")
		}
		ch, err := a.Store.GetNotifier(rest[0])
		if err != nil {
			return err
		}
		host, _ := os.Hostname()
		if host == "" {
			host = "localhost"
		}
		ev := notify.Event{
			Host:      host,
			JobName:   "test",
			Status:    "TEST",
			StartedAt: time.Now(),
			Title:     fmt.Sprintf("🔔 [cronctl] 通知测试 (%s)", host),
			Summary:   fmt.Sprintf("渠道 %s (%s) 配置成功，收到此消息说明告警链路正常。", ch.Name, ch.Type),
		}
		if err := a.Sender.Send(ctx, ch, ev); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "✅ 测试通知已发送到 %s (%s)\n", ch.Name, ch.Type)
		return nil

	case "rm", "remove", "delete":
		if len(rest) < 1 {
			return errors.New("用法: cronctl notify rm <name>")
		}
		if err := a.Store.DeleteNotifier(rest[0]); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "🗑️  已删除通知渠道 %s\n", rest[0])
		return nil

	default:
		return fmt.Errorf("未知 notify 子命令 %q，支持: set, list, test, rm", sub)
	}
}

func formatResult(r model.RunRecord) string {
	dur := (time.Duration(r.DurationMs) * time.Millisecond).Round(time.Millisecond)
	if r.TimedOut {
		return fmt.Sprintf("TIMEOUT %s", dur)
	}
	if r.ExitCode == 0 {
		return fmt.Sprintf("OK %s", dur)
	}
	return fmt.Sprintf("FAIL(%d) %s", r.ExitCode, dur)
}

func maskURL(raw string) string {
	if len(raw) <= 28 {
		return raw
	}
	return raw[:22] + "..." + raw[len(raw)-6:]
}
