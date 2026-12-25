package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/9star-academy/cronctl/internal/model"
	"github.com/9star-academy/cronctl/internal/store"
)

func (a *App) runInteractiveMenu(ctx context.Context) int {
	scanner := bufio.NewScanner(a.Stdin)
	readLine := func(prompt string) (string, bool) {
		fmt.Fprint(a.Stdout, prompt)
		if !scanner.Scan() {
			return "", false
		}
		return strings.TrimSpace(scanner.Text()), true
	}

	p := a.ui()
	host, _ := os.Hostname()
	if host == "" {
		host = "localhost"
	}

	for {
		jobs, _ := a.Store.ListJobs()
		notifiers, _ := a.Store.ListNotifiers()

		okCount, failCount := 0, 0
		failingName := ""
		for _, j := range jobs {
			if j.Paused {
				continue
			}
			hist, _ := a.Store.ReadHistory(j.Name, 5)
			if store.ConsecutiveFailures(hist) > 0 {
				failCount++
				if failingName == "" {
					failingName = j.Name
				}
			} else {
				okCount++
			}
		}

		chNames := make([]string, 0, len(notifiers))
		for _, n := range notifiers {
			chNames = append(chNames, n.Name)
		}

		fmt.Fprintln(a.Stdout)
		fmt.Fprintf(a.Stdout, "%s %s  %s  %s  %s  %s / %s\n",
			p.Paint("cronctl", p.Accent),
			p.Paint(a.Version, p.Dim),
			p.Paint("·", p.Dim),
			p.Paint(host, p.Dim),
			p.Paint("·", p.Dim),
			p.Paint(fmt.Sprintf("%d 正常", okCount), p.OK),
			p.Paint(fmt.Sprintf("%d 失败", failCount), p.Err),
		)
		fmt.Fprintln(a.Stdout, p.Rule(76))

		listSuffix := ""
		if failingName != "" {
			listSuffix = "   " + p.Paint(failingName+" 失败", p.Err)
		}
		notifySuffix := ""
		if len(chNames) > 0 {
			notifySuffix = "   " + p.Paint(strings.Join(chNames, ", "), p.Dim)
		}

		fmt.Fprintf(a.Stdout, "  %s 任务总览%s\n", p.Paint("1.", p.Accent), listSuffix)
		fmt.Fprintf(a.Stdout, "  %s 新增定时任务\n", p.Paint("2.", p.Accent))
		fmt.Fprintf(a.Stdout, "  %s 立即试跑\n", p.Paint("3.", p.Accent))
		fmt.Fprintf(a.Stdout, "  %s 执行日志\n", p.Paint("4.", p.Accent))
		fmt.Fprintf(a.Stdout, "  %s 暂停与恢复\n", p.Paint("5.", p.Accent))
		fmt.Fprintf(a.Stdout, "  %s 删除任务\n", p.Paint("6.", p.Accent))
		fmt.Fprintf(a.Stdout, "  %s 通知渠道%s\n", p.Paint("7.", p.Accent), notifySuffix)
		fmt.Fprintf(a.Stdout, "  %s\n", p.Paint("0. 退出", p.Dim))
		fmt.Fprintln(a.Stdout, p.Rule(76))
		fmt.Fprintln(a.Stdout, p.Paint("输入数字并按 Enter 确认，0 退出。", p.Dim))

		choice, ok := readLine(p.Paint("请选择：", p.Accent))
		if !ok || choice == "0" || choice == "q" || choice == "quit" {
			return 0
		}

		var err error
		switch choice {
		case "1":
			err = a.cmdList(ctx, nil)
		case "2":
			err = a.menuAddJob(ctx, readLine)
		case "3":
			if name, ok := a.pickJob(jobs, "试跑", readLine); ok {
				_, err = a.cmdRun(ctx, []string{name}, true)
			}
		case "4":
			if name, ok := a.pickJob(jobs, "查看日志", readLine); ok {
				err = a.cmdLogs([]string{name, "--last", "5"})
			}
		case "5":
			if name, ok := a.pickJob(jobs, "暂停或恢复", readLine); ok {
				job, gerr := a.Store.GetJob(name)
				if gerr != nil {
					err = gerr
				} else {
					err = a.cmdPause(ctx, []string{name}, !job.Paused)
				}
			}
		case "6":
			if name, ok := a.pickJob(jobs, "删除", readLine); ok {
				confirm, ok2 := readLine(fmt.Sprintf("确认删除任务 %s？[y/N]：", name))
				if ok2 && (strings.EqualFold(confirm, "y") || strings.EqualFold(confirm, "yes")) {
					err = a.cmdRemove(ctx, []string{name})
				}
			}
		case "7":
			err = a.menuNotify(ctx, readLine)
		default:
			fmt.Fprintln(a.Stdout, p.Paint("无效选项，请输入 0~7。", p.Warn))
		}
		if err != nil {
			fmt.Fprintf(a.Stderr, "%s %v\n", p.Paint("× 错误:", p.Err), err)
		}
	}
}

func (a *App) pickJob(jobs []model.Job, action string, readLine func(string) (string, bool)) (string, bool) {
	p := a.ui()
	if len(jobs) == 0 {
		fmt.Fprintln(a.Stdout, p.Paint("暂无定时任务。", p.Dim))
		return "", false
	}
	fmt.Fprintf(a.Stdout, "\n选择要%s的任务：\n", action)
	for i, j := range jobs {
		st := p.Paint("active", p.OK)
		if j.Paused {
			st = p.Paint("paused", p.Warn)
		}
		fmt.Fprintf(a.Stdout, "  %s %-18s %s  %s\n", p.Paint(fmt.Sprintf("%d.", i+1), p.Accent), j.Name, st, p.Paint(j.ScheduleRaw, p.Dim))
	}
	raw, ok := readLine(p.Paint("输入编号（0 返回）：", p.Accent))
	if !ok || raw == "" || raw == "0" {
		return "", false
	}
	idx, err := strconv.Atoi(raw)
	if err != nil || idx < 1 || idx > len(jobs) {
		fmt.Fprintln(a.Stdout, p.Paint("编号无效。", p.Warn))
		return "", false
	}
	return jobs[idx-1].Name, true
}

func (a *App) menuAddJob(ctx context.Context, readLine func(string) (string, bool)) error {
	p := a.ui()
	fmt.Fprintln(a.Stdout, "\n"+p.Paint("新增定时任务", p.Bold))
	name, ok := readLine("  任务名称（如 db-backup）：")
	if !ok || name == "" {
		return nil
	}
	mode, ok := readLine("  调度方式 [1] 常用周期（如 daily 03:00 / 5m） [2] 5段 Cron：")
	if !ok {
		return nil
	}
	args := []string{name}
	if mode == "2" {
		expr, ok := readLine("  Cron 表达式（如 */5 * * * *）：")
		if !ok || expr == "" {
			return nil
		}
		args = append(args, "--cron", expr)
	} else {
		every, ok := readLine("  执行周期（如 5m / 6h / daily 03:00）：")
		if !ok || every == "" {
			return nil
		}
		args = append(args, "--every", every)
	}
	cmdStr, ok := readLine("  执行命令：")
	if !ok || cmdStr == "" {
		return nil
	}
	args = append(args, "--cmd", cmdStr)
	if timeout, ok := readLine("  超时时间（默认 10m，回车跳过）："); ok && timeout != "" {
		args = append(args, "--timeout", timeout)
	}
	if ch, ok := readLine("  失败告警渠道名（回车跳过）："); ok && ch != "" {
		args = append(args, "--notify", ch)
	}
	if err := a.cmdAdd(ctx, args); err != nil {
		return err
	}
	if runNow, ok := readLine("  立即试跑验证？[y/N]："); ok && strings.EqualFold(runNow, "y") {
		_, _ = a.cmdRun(ctx, []string{name}, true)
	}
	return nil
}

func (a *App) menuNotify(ctx context.Context, readLine func(string) (string, bool)) error {
	p := a.ui()
	fmt.Fprintln(a.Stdout, "\n"+p.Paint("通知渠道", p.Bold))
	_ = a.cmdNotify(ctx, []string{"list"})
	fmt.Fprintf(a.Stdout, "\n  %s 新增/修改渠道\n  %s 测试发送\n  %s 删除渠道\n  %s\n",
		p.Paint("1.", p.Accent), p.Paint("2.", p.Accent), p.Paint("3.", p.Accent), p.Paint("0. 返回", p.Dim))
	sub, ok := readLine(p.Paint("请选择：", p.Accent))
	if !ok || sub == "" || sub == "0" {
		return nil
	}
	switch sub {
	case "1":
		name, ok := readLine("  渠道名称（如 ops）：")
		if !ok || name == "" {
			return nil
		}
		typ, ok := readLine("  类型（bark / telegram / feishu / dingtalk / webhook）：")
		if !ok || typ == "" {
			return nil
		}
		urlStr, ok := readLine("  推送 URL：")
		if !ok || urlStr == "" {
			return nil
		}
		args := []string{"set", name, "--type", typ, "--url", urlStr}
		if typ == model.NotifierTelegram {
			cid, ok := readLine("  Telegram chat_id：")
			if !ok || cid == "" {
				return nil
			}
			args = append(args, "--chat-id", cid)
		}
		return a.cmdNotify(ctx, args)
	case "2":
		name, ok := readLine("  要测试的渠道名：")
		if !ok || name == "" {
			return nil
		}
		return a.cmdNotify(ctx, []string{"test", name})
	case "3":
		name, ok := readLine("  要删除的渠道名：")
		if !ok || name == "" {
			return nil
		}
		return a.cmdNotify(ctx, []string{"rm", name})
	default:
		return nil
	}
}
