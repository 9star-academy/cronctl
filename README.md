<div align="center">

<h1>cronctl</h1>

<p><strong>一行命令管好 Linux 定时任务。</strong><br>
基于 systemd timer · 零守护进程 · 同环境试跑 · 执行历史 · 失败告警推送</p>

<p>
  <a href="https://github.com/9star-academy/cronctl/actions/workflows/ci.yml"><img src="https://img.shields.io/badge/CI-GitHub_Actions-2563eb?style=flat-square" alt="CI"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.24+"></a>
  <a href="#支持环境"><img src="https://img.shields.io/badge/Linux-amd64%20%7C%20arm64-475569?style=flat-square" alt="Linux amd64 | arm64"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-22c55e?style=flat-square" alt="MIT License"></a>
</p>

<p>
  <a href="#核心特性">核心特性</a> ·
  <a href="#一键安装">一键安装</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#命令速查">命令速查</a> ·
  <a href="#通知渠道">通知渠道</a> ·
  <a href="#开发与验证">开发与验证</a>
</p>

</div>

---

`cronctl` 是 [九星学院 (9star-academy)](https://github.com/9star-academy) 极简 Linux 运维家族成员，用来替代难用的 `crontab -e`。

**纯 Go 标准库编写，无任何第三方依赖，不运行常驻守护进程**——定时调度完全托管给系统原生 `systemd timer`，只在触发瞬间执行任务、记录耗时与输出尾部，并在失败或超时后立即推送告警。

## 核心特性

- **零守护进程**：每条任务生成一对 `cronctl-<name>.service` + `cronctl-<name>.timer`，不占常驻内存、开机自动恢复。
- **人类可读周期 + 标准 Cron 双支持**：同时支持 `--every "daily 03:00"` / `--every 5m` 和 `--cron "*/5 * * * *"`，自动校验并转换为 `systemd OnCalendar`。
- **同环境立即试跑**：`cronctl run <name>` 复用完全一致的运行用户、工作目录、环境变量和超时设置，告别 `crontab` 改完干等排错。
- **自带执行历史与连续失败统计**：每次执行自动记录起止时间、耗时、退出码、是否超时及最近 4KB 输出尾部，`cronctl list` 一屏掌握所有任务状态。
- **开箱即用的失败告警**：内置 **Bark / Telegram / 飞书 / 钉钉 / 通用 Webhook**，配置文件自动 `0600` 权限保护，支持 `cronctl notify test` 一键验通。
- **与九星家族天然闭环**：`servctl` 管 7×24 常驻服务，`cronctl` 管定时任务与告警，也可直接托管 `bakctl` 备份命令并补齐失败推送。

## 支持环境

- Linux + `systemd`（推荐 Ubuntu 22.04 / 24.04 LTS、Debian 12 / 13），提供 `amd64` / `arm64` 单二进制发布包。
- 写入 `/etc/systemd/system` 和 `/etc/cronctl` 需要 `sudo` / `root` 权限；任务本身可通过 `--user` 指定普通用户执行。
- 支持 `--dry-run` 在任意系统（含 macOS）预览生成的 systemd unit 文件。

## 一键安装

发布正式 Release 后，可在 Linux 服务器直接运行：

```bash
curl -fsSL https://raw.githubusercontent.com/9star-academy/cronctl/main/scripts/install.sh | sudo bash
```

国内服务器可通过 `CRONCTL_REPO_URL` 指定镜像源（仍强制 HTTPS 与 SHA-256 校验）：

```bash
curl -fsSL https://raw.githubusercontent.com/9star-academy/cronctl/main/scripts/install.sh -o /tmp/cronctl-install.sh
sudo env CRONCTL_REPO_URL=https://你的镜像地址/9star-academy/cronctl bash /tmp/cronctl-install.sh
```

### 从源码构建

```bash
git clone https://github.com/9star-academy/cronctl.git
cd cronctl
go test ./...
CGO_ENABLED=0 go build -o cronctl ./cmd/cronctl
sudo install -m 0755 cronctl /usr/local/bin/cronctl
```

## 快速开始

### 1. 配置一个通知渠道并测试

```bash
# 以 Bark 为例（也支持 telegram / feishu / dingtalk / webhook）
sudo cronctl notify set ops --type bark --url "https://api.day.app/YOUR_KEY/"
sudo cronctl notify test ops
```

### 2. 添加定时任务

```bash
# 人类可读周期：每天凌晨 3 点执行备份，失败自动推送到 ops
sudo cronctl add db-backup \
  --every "daily 03:00" \
  --timeout 15m \
  --cmd "/usr/local/bin/bakctl run" \
  --notify ops

# 标准 5 段 cron：每 5 分钟做一次接口拨测，30 秒超时
sudo cronctl add health-check \
  --cron "*/5 * * * *" \
  --timeout 30s \
  --cmd "curl -fsS https://example.com/healthz" \
  --notify ops
```

### 3. 立即试跑 & 查看状态

```bash
# 同环境立即试跑（实时回显输出与耗时）
sudo cronctl run db-backup

# 一屏总览所有任务、上次结果、连续失败次数与下次触发时间
sudo cronctl list

# 查看最近 5 次执行记录与失败输出尾部
sudo cronctl logs db-backup --last 5
```

## 命令速查

| 命令 | 说明 |
| --- | --- |
| `cronctl add <name> --every ... \| --cron ... --cmd ...` | 添加或更新定时任务（支持 `--user`、`--dir`、`--env`、`--timeout`、`--jitter`、`--notify`、`--notify-on`、`--dry-run`） |
| `cronctl list [--json]` | 查看所有任务状态、上次结果、连续失败数及下次执行时间 |
| `cronctl status <name> [--json]` | 查看单个任务的完整配置与最近 5 次运行摘要 |
| `cronctl run <name> [--notify]` | 立即同环境试跑一次（默认不发通知，加 `--notify` 按任务策略触发） |
| `cronctl logs <name> [--last 5] [--full] [--json]` | 查看最近执行历史与输出尾部 |
| `cronctl pause <name>` / `cronctl resume <name>` | 暂停或恢复 systemd timer |
| `cronctl rm <name> [--purge-logs]` | 停止并删除任务与 systemd 单元（可选清理历史） |
| `cronctl notify set\|list\|test\|rm` | 管理并测试告警通知渠道 |

## 通知渠道

| 类型 | 示例命令 |
| --- | --- |
| `bark` | `cronctl notify set ops --type bark --url "https://api.day.app/<KEY>/"` |
| `telegram` | `cronctl notify set tg --type telegram --url "https://api.telegram.org/bot<TOKEN>/sendMessage" --chat-id "<CHAT_ID>"` |
| `feishu` | `cronctl notify set fs --type feishu --url "https://open.feishu.cn/open-apis/bot/v2/hook/<ID>"` |
| `dingtalk` | `cronctl notify set dd --type dingtalk --url "https://oapi.dingtalk.com/robot/send?access_token=<TOKEN>"` |
| `webhook` | `cronctl notify set hook --type webhook --url "https://example.com/cronctl-hook"` |

## 文件位置

- 任务配置：`/etc/cronctl/jobs/<name>.json`
- 通知配置：`/etc/cronctl/notifiers.json`（权限 `0600`）
- 执行历史：`/var/lib/cronctl/history/<name>.jsonl`（默认保留最近 100 次）
- systemd 单元：`/etc/systemd/system/cronctl-<name>.service` 与 `.timer`

## 开发与验证

```bash
gofmt -w cmd internal
go vet ./...
go test -race -v ./...
bash -n scripts/install.sh
```
