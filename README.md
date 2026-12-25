<div align="center">

<img src="docs/assets/hero-banner.svg" alt="cronctl — 零守护进程 Linux 定时任务管家" width="100%">

<p><strong>一行命令管好 Linux 定时任务。</strong><br>
基于 systemd timer · 零守护进程 · 并发锁 · 同环境试跑 · 7 次节拍趋势 · 失败重试与恢复推送</p>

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
  <a href="#九星学院运维套件">九星套件</a> ·
  <a href="#开发与验证">开发与验证</a>
</p>

</div>

---

`cronctl` 是 [九星学院 (9star-academy)](https://github.com/9star-academy) 极简 Linux 运维家族成员，用来替代难用的 `crontab -e`。

**纯 Go 标准库编写，无任何第三方依赖，不运行常驻守护进程**——定时调度完全托管给系统原生 `systemd timer`，只在触发瞬间执行任务、通过 `flock` 防止并发撞车、记录耗时与输出尾部，并在失败、超时或故障恢复时立即推送通知。

## 核心特性

- **零守护进程 + 并发保护**：每条任务生成一对 `cronctl-<name>.service` + `cronctl-<name>.timer`，不占常驻内存、开机自动恢复；执行期使用非阻塞 `flock` 防止手动试跑与定时触发重叠。
- **人类可读周期 + 5 段 Cron + 旧任务一键迁移**：支持 `--every "daily 03:00"` / `--every 5m` 与 `--cron "*/5 * * * *"`，并提供 `cronctl import-crontab --dry-run` 一键预览并迁移现有 `crontab`。
- **同环境立即试跑**：`cronctl run <name>` 复用完全一致的运行用户、工作目录、环境变量和超时设置，告别 `crontab` 改完干等排错。
- **7 次节拍矩阵与执行历史**：每次执行自动记录起止时间、耗时、尝试次数、退出码、是否超时及最近 4KB 输出尾部，`cronctl list` 直接呈现 `■ ■ ■ ■ ■ × ×` 趋势与下次触发时间。
- **失败重试 + 自动恢复通知**：支持 `--retry` 与 `--retry-delay` 抗网络偶发抖动；内置 **Bark / Telegram / 飞书 / 钉钉 / 通用 Webhook**（`0600` 权限保存），连续失败后首次跑通自动发送恢复提醒。
- **中文交互菜单 + 一键自更新**：TTY 下直接运行 `sudo cronctl` 进入中文数字菜单；`sudo cronctl update` 自动拉取最新正式 Release 并校验 SHA-256 原子替换。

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

后续自更新：

```bash
sudo cronctl update
cronctl --version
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

### 1. 打开交互菜单或配置通知渠道

在终端直接输入 `sudo cronctl` 即可进入中文数字菜单；命令行模式如下：

```bash
# 以 Bark 为例（也支持 telegram / feishu / dingtalk / webhook）
sudo cronctl notify set ops --type bark --url "https://api.day.app/YOUR_KEY/"
sudo cronctl notify test ops
```

### 2. 添加定时任务（或一键导入旧 crontab）

```bash
# 人类可读周期：每天凌晨 3 点调用 bakctl 备份并试恢复，失败重试 1 次后推送告警
sudo cronctl add db-backup \
  --every "daily 03:00" \
  --timeout 15m \
  --retry 1 \
  --retry-delay 10s \
  --cmd "/usr/local/bin/bakctl run pg-prod --verify" \
  --notify ops

# 标准 5 段 cron：每 5 分钟做一次接口拨测，30 秒超时
sudo cronctl add health-check \
  --cron "*/5 * * * *" \
  --timeout 30s \
  --retry 2 \
  --cmd "curl -fsS https://example.com/healthz" \
  --notify ops

# 预览并一键导入当前用户的 crontab -l
sudo cronctl import-crontab --dry-run
sudo cronctl import-crontab --notify ops
```

### 3. 立即试跑 & 查看状态

```bash
# 同环境立即试跑（实时回显输出与耗时）
sudo cronctl run db-backup

# 一屏总览所有任务、7 次节拍矩阵、上次结果与下次触发时间
sudo cronctl list

# 查看最近 5 次执行记录与失败输出尾部
sudo cronctl logs health-check --last 5 --full
```

## 命令速查

| 命令 | 说明 |
| --- | --- |
| `sudo cronctl` | 在交互式终端打开中文数字管理菜单 |
| `cronctl add <name> --every ... \| --cron ... --cmd ...` | 添加或更新定时任务（支持 `--user`、`--dir`、`--env`、`--timeout`、`--jitter`、`--retry`、`--retry-delay`、`--notify`、`--notify-on`、`--dry-run`） |
| `cronctl list [--json]` | 查看所有任务状态、7 次节拍矩阵（`■ / × / ◔ / ·`）、上次结果及下次执行时间 |
| `cronctl status <name> [--json]` | 查看单个任务的完整配置与最近 5 次运行摘要 |
| `cronctl run <name> [--notify]` | 立即同环境试跑一次（默认不发通知，加 `--notify` 按任务策略触发） |
| `cronctl logs <name> [--last 5] [--full] [--json]` | 查看最近执行历史与输出尾部 |
| `cronctl pause <name>` / `cronctl resume <name>` | 暂停或恢复 systemd timer |
| `cronctl rm <name> [--purge-logs]` | 停止并删除任务与 systemd 单元（可选清理历史） |
| `cronctl notify set\|list\|test\|rm` | 管理并测试告警通知渠道 |
| `cronctl import-crontab [--file ...] [--notify ...] [--dry-run]` | 从 `crontab -l` 或指定文件预览并批量迁移任务 |
| `cronctl update` | 检查最新正式 Release，SHA-256 校验后原子自更新 |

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
- 并发锁：`/var/lib/cronctl/history/.locks/<name>.lock`
- systemd 单元：`/etc/systemd/system/cronctl-<name>.service` 与 `.timer`

## 九星学院运维套件

| 工具 | 职责 | 核心特点 |
| --- | --- | --- |
| [ShellReady](https://github.com/9star-academy/ShellReady) | 新机终端与 BBR | 一条命令配好 Zsh、Starship、Atuin、zoxide、trzsz 与 BBR |
| [servctl](https://github.com/9star-academy/servctl) | 常驻服务托管 | systemd service、原子回滚、持久化健康探活、环境变量增量管理 |
| [bakctl](https://github.com/9star-academy/bakctl) | 加密冷备与恢复 | 文件 / SQLite / PostgreSQL、AES-256-GCM、本地 / S3 / R2、试恢复校验 |
| **cronctl**（当前） | 定时调度与告警 | systemd timer、同环境试跑、7 次节拍趋势、Bark / TG / 飞书 / 钉钉推送 |

## 开发与验证

```bash
gofmt -w cmd internal
go vet ./...
go test -race -v ./...
bash -n scripts/install.sh
```
