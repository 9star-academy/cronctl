<div align="center">

<img src="docs/assets/hero-banner.svg" alt="cronctl — 零守护进程 Linux 定时任务与告警管家" width="100%">

<p>
  <a href="#一键安装">一键安装</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#命令速查">命令速查</a> ·
  <a href="#通知渠道">通知渠道</a> ·
  <a href="#九星学院运维套件">九星套件</a> ·
  <a href="#开发与验证">开发验证</a>
</p>

</div>

---

Go 编写，**无第三方 Go 依赖，不运行常驻守护进程**。调度完全托管给系统原生 `systemd timer`，替代难用的 `crontab -e`，适用于 Ubuntu 22.04+ / Debian 12+（`amd64` / `arm64`）。

| 能力 | 说明 |
| --- | --- |
| **零守护进程 + 并发锁** | 每条任务生成 `cronctl-<name>.service/.timer`，执行期通过 `flock` 防止手动试跑与定时触发重叠 |
| **双周期语法 + 旧任务迁移** | 支持 `--every "daily 03:00"` / `--cron "*/5 * * * *"`，提供 `import-crontab --dry-run` 一键迁移 |
| **同环境试跑 + 7 次节拍** | `cronctl run` 同用户同环境即时回显；`cronctl list` 展示 `■ ■ ■ ■ ■ × ×` 历史趋势与下次触发 |
| **失败重试 + 恢复推送** | `--retry` 抗抖动；内置 Bark / Telegram / 飞书 / 钉钉 / Webhook（`0600` 保护），恢复时自动发通知 |

<p align="center">
  <img src="docs/assets/preview-cli.svg" alt="cronctl 终端实机示例：7 次节拍矩阵与同环境试跑推送" width="100%">
</p>

## 一键安装

```bash
curl -fsSL https://raw.githubusercontent.com/9star-academy/cronctl/main/scripts/install.sh | sudo bash
```

<details>
<summary><strong>国内镜像源、自更新与源码构建</strong></summary>

```bash
# 国内镜像安装（仍强制 HTTPS 与 SHA-256 校验）
curl -fsSL https://raw.githubusercontent.com/9star-academy/cronctl/main/scripts/install.sh -o /tmp/cronctl-install.sh
sudo env CRONCTL_REPO_URL=https://你的镜像地址/9star-academy/cronctl bash /tmp/cronctl-install.sh

# 一键自更新到最新正式版
sudo cronctl update
cronctl --version

# 从源码构建（需要 Go 1.24+）
git clone https://github.com/9star-academy/cronctl.git
cd cronctl
go test ./...
CGO_ENABLED=0 go build -o cronctl ./cmd/cronctl
sudo install -m 0755 cronctl /usr/local/bin/cronctl
```

- 写入 `/etc/systemd/system` 与 `/etc/cronctl` 需要 `sudo`；任务命令可通过 `--user` 指定普通用户执行。
- 任意系统（含 macOS）均可运行 `cronctl add ... --dry-run` 预览生成的 systemd unit。

</details>

## 快速开始

> [!TIP]
> 在交互式终端直接运行 `sudo cronctl`（不带参数）即可进入中文数字管理菜单；脚本与命令行使用如下：

```bash
# 1. 配置告警渠道并测通
sudo cronctl notify set ops --type bark --url "https://api.day.app/YOUR_KEY/"
sudo cronctl notify test ops

# 2. 添加定时任务（托管 bakctl 备份并试恢复，失败重试 1 次后推送告警）
sudo cronctl add db-backup \
  --every "daily 03:00" \
  --timeout 15m \
  --retry 1 --retry-delay 10s \
  --cmd "/usr/local/bin/bakctl run pg-prod --verify" \
  --notify ops

# 3. 同环境立即试跑 & 查看 7 次节拍总览
sudo cronctl run db-backup
sudo cronctl list
```

一键迁移服务器现有 `crontab`：

```bash
sudo cronctl import-crontab --dry-run        # 先预览解析结果
sudo cronctl import-crontab --notify ops     # 正式导入并统一绑定告警渠道
```

## 命令速查

| 命令 | 说明 |
| --- | --- |
| `sudo cronctl` | 打开交互式中文数字菜单 |
| `cronctl add <name> --every ... \| --cron ... --cmd ...` | 添加或更新任务（支持 `--user`、`--dir`、`--env`、`--timeout`、`--jitter`、`--retry`、`--retry-delay`、`--notify`、`--notify-on`、`--dry-run`） |
| `cronctl list [--json]` | 查看全部任务、7 次节拍矩阵（`■ / × / ◔ / ·`）、上次结果与下次触发 |
| `cronctl status <name> [--json]` | 查看单个任务完整配置与最近 5 次运行摘要 |
| `cronctl run <name> [--notify]` | 同环境立即试跑并实时输出（默认不发告警，加 `--notify` 按策略触发） |
| `cronctl logs <name> [--last 5] [--full] [--json]` | 查看最近执行历史与输出尾部（保留最近 100 次、4KB 尾部） |
| `cronctl pause <name>` / `cronctl resume <name>` | 暂停或恢复 systemd timer |
| `cronctl rm <name> [--purge-logs]` | 删除任务与 systemd 单元（可选清理历史） |
| `cronctl notify set\|list\|test\|rm` | 管理与测试通知渠道 |
| `cronctl import-crontab [--file ...] [--notify ...] [--dry-run]` | 从 `crontab -l` 或文件批量迁移任务 |
| `cronctl update` | 检查最新正式 Release，SHA-256 校验后原子自更新 |

## 通知渠道

| 类型 | 配置示例 |
| --- | --- |
| `bark` | `cronctl notify set ops --type bark --url "https://api.day.app/<KEY>/"` |
| `telegram` | `cronctl notify set tg --type telegram --url "https://api.telegram.org/bot<TOKEN>/sendMessage" --chat-id "<CHAT_ID>"` |
| `feishu` | `cronctl notify set fs --type feishu --url "https://open.feishu.cn/open-apis/bot/v2/hook/<ID>"` |
| `dingtalk` | `cronctl notify set dd --type dingtalk --url "https://oapi.dingtalk.com/robot/send?access_token=<TOKEN>"` |
| `webhook` | `cronctl notify set hook --type webhook --url "https://example.com/cronctl-hook"` |

<details>
<summary><strong>文件位置与调度语法参考</strong></summary>

- 任务配置：`/etc/cronctl/jobs/<name>.json`
- 通知配置：`/etc/cronctl/notifiers.json`（权限 `0600`，普通用户任务无法读取）
- 执行历史：`/var/lib/cronctl/history/<name>.jsonl`（默认保留 100 条）
- 并发锁：`/var/lib/cronctl/history/.locks/<name>.lock`
- systemd 单元：`/etc/systemd/system/cronctl-<name>.service` 与 `.timer`
- `--every` 支持：`5m` / `15m` / `1h` / `6h`、`hourly` / `daily` / `weekly` / `monthly`、`"daily 03:30"`、`"weekly sun 04:00"`、`"mon 09:00"`、`"monthly 1 02:00"`；`--cron` 支持标准 5 段表达式（如 `"*/5 * * * *"`、`"0 9 * * 1-5"`）。

</details>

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

---

基于 [MIT License](LICENSE) 开源 · ReedTang666 ♥️ you
