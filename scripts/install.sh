#!/usr/bin/env bash
set -euo pipefail

die() { printf '错误: %s\n' "$*" >&2; exit 1; }

# TrueColor / 256color / plain terminal styling (cronctl palette: Terracotta #DA7756)
C_RESET=''; C_ACCENT=''; C_SHADOW=''; C_BOLD=''; C_DIM=''; C_OK=''
if [[ -t 1 && ${TERM:-dumb} != dumb && -z ${NO_COLOR:-} ]]; then
  C_RESET=$'\033[0m'
  case "${COLORTERM:-}:${TERM:-}" in
    truecolor:*|24bit:*|*:xterm-kitty|*:xterm-ghostty|*:*direct*)
      C_ACCENT=$'\033[38;2;218;119;86m'
      C_SHADOW=$'\033[38;2;108;62;46m'
      C_BOLD=$'\033[1;38;2;240;238;232m'
      C_DIM=$'\033[38;2;133;126;117m'
      C_OK=$'\033[38;2;108;194;147m'
      ;;
    *:*-256color*)
      C_ACCENT=$'\033[38;5;173m'
      C_SHADOW=$'\033[38;5;95m'
      C_BOLD=$'\033[1;38;5;255m'
      C_DIM=$'\033[38;5;244m'
      C_OK=$'\033[38;5;114m'
      ;;
    *)
      C_ACCENT=$'\033[33m'; C_SHADOW=$'\033[90m'; C_BOLD=$'\033[1;37m'
      C_DIM=$'\033[90m'; C_OK=$'\033[32m'
      ;;
  esac
fi

print_logo() {
  local line
  while IFS= read -r line; do
    if [[ -n $C_ACCENT ]]; then
      line=${line//█/${C_ACCENT}█${C_RESET}}
      line=${line//╔/${C_SHADOW}╔${C_RESET}}
      line=${line//╗/${C_SHADOW}╗${C_RESET}}
      line=${line//╚/${C_SHADOW}╚${C_RESET}}
      line=${line//╝/${C_SHADOW}╝${C_RESET}}
      line=${line//═/${C_SHADOW}═${C_RESET}}
      line=${line//║/${C_SHADOW}║${C_RESET}}
    fi
    printf '%s\n' "$line"
  done <<'EOF'
 ██████╗██████╗  ██████╗ ███╗   ██╗ ██████╗████████╗██╗     
██╔════╝██╔══██╗██╔═══██╗████╗  ██║██╔════╝╚══██╔══╝██║     
██║     ██████╔╝██║   ██║██╔██╗ ██║██║        ██║   ██║     
██║     ██╔══██╗██║   ██║██║╚██╗██║██║        ██║   ██║     
╚██████╗██║  ██║╚██████╔╝██║ ╚████║╚██████╗   ██║   ███████╗
 ╚═════╝╚═╝  ╚═╝ ╚═════╝ ╚═╝  ╚═══╝ ╚═════╝   ╚═╝   ╚══════╝
EOF
}

[[ $# -le 1 ]] || die '用法: install.sh [vX.Y.Z]'
[[ $(uname -s) == Linux ]] || die '仅支持 Linux 服务器。'
[[ $(id -u) == 0 ]] || die '请使用 sudo bash 执行安装脚本。'
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "不支持的 CPU 架构: $(uname -m)" ;;
esac
for tool in curl tar sha256sum install mktemp awk; do
  command -v "$tool" >/dev/null 2>&1 || die "缺少命令: $tool"
done

repo=${CRONCTL_REPO_URL:-https://github.com/9star-academy/cronctl}
repo=${repo%/}
[[ $repo =~ ^https://[^/@[:space:]]+(/.*)?$ ]] || die 'CRONCTL_REPO_URL 必须是有效的 https:// 地址。'
version=${1:-latest}
download() {
  curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
    --connect-timeout 15 --max-time 180 --retry 2 "$@"
}
if [[ $version == latest ]]; then
  resolved=$(download -o /dev/null -w '%{url_effective}' "$repo/releases/latest") || die '找不到最新 Release；请确认仓库已发布版本，且服务器能访问 GitHub。'
  if [[ $resolved == "$repo/releases" || $resolved == "$repo/releases/" ]]; then
    die "仓库尚未发布正式 Release；请先发布包含 cronctl_linux_${arch}.tar.gz 和 checksums.txt 的正式版本：$repo/releases"
  fi
  [[ $resolved == "$repo/releases/tag/"* ]] || die '无法解析最新 Release。'
  version=${resolved##*/}
fi
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die '版本号格式必须为 vX.Y.Z。'

target_dir=${CRONCTL_INSTALL_DIR:-/usr/local/bin}
[[ $target_dir == /* ]] || die '安装目录必须为绝对路径。'
target="$target_dir/cronctl"
[[ ! -L $target ]] || die "拒绝覆盖符号链接: $target"
[[ ! -e $target || -f $target ]] || die "目标不是普通文件: $target"

tmp=$(mktemp -d)
staged=
cleanup() {
  rm -rf "$tmp"
  if [[ -n $staged ]]; then rm -f "$staged"; fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

archive="cronctl_linux_${arch}.tar.gz"
base="$repo/releases/download/$version"
download -o "$tmp/$archive" "$base/$archive" || die '下载失败；请检查版本资产是否完整及 GitHub 网络连通性。'
download -o "$tmp/checksums.txt" "$base/checksums.txt" || die '下载校验文件失败。'
checksum=$(awk -v name="$archive" '$2 == name {print $1}' "$tmp/checksums.txt")
[[ $checksum =~ ^[0-9a-fA-F]{64}$ ]] || die '校验文件缺少唯一有效的 SHA-256 条目。'
printf '%s  %s\n' "$checksum" "$archive" > "$tmp/verify.txt"
(cd "$tmp" && sha256sum -c verify.txt >/dev/null) || die 'SHA-256 校验失败，未安装。'
tar -xzOf "$tmp/$archive" cronctl > "$tmp/cronctl" || die '解压失败。'
[[ -s $tmp/cronctl ]] || die '发布包中的程序为空。'
mkdir -p "$target_dir"
staged=$(mktemp "$target_dir/.cronctl-install.XXXXXX")
install -m 0755 "$tmp/cronctl" "$staged"
mv -f "$staged" "$target"
staged=

printf '\n'
print_logo
printf '%b%s %s%b %b— 零守护进程 Linux 定时任务管家，自带试跑与失败推送%b\n' "$C_BOLD" "cronctl" "$version" "$C_RESET" "$C_DIM" "$C_RESET"
printf '%b作者：%b%s%b  |  GitHub：%bhttps://github.com/9star-academy/cronctl\n' "$C_DIM" "$C_ACCENT" "tangbaichuan" "$C_DIM" "$C_RESET"
printf '%b────────────────────────────────────────────────────────────────────────────%b\n' "$C_DIM" "$C_RESET"
printf '%b✓%b [1/3] 环境校验  Linux · %s · systemd timer\n' "$C_OK" "$C_RESET" "$arch"
printf '%b✓%b [2/3] 校验产物  %s · SHA-256 通过\n' "$C_OK" "$C_RESET" "$archive"
printf '%b✓%b [3/3] 安装完成  %s\n\n' "$C_OK" "$C_RESET" "$target"
printf '%b九星学院工具链（github.com/9star-academy）%b\n' "$C_DIM" "$C_RESET"
printf '  %bShellReady   服务器终端与 BBR%b\n' "$C_DIM" "$C_RESET"
printf '  %bservctl      常驻服务托管%b\n' "$C_DIM" "$C_RESET"
printf '  %bbakctl       加密备份与恢复%b\n' "$C_DIM" "$C_RESET"
printf '%b> cronctl      定时任务与告警                [当前 %s]%b\n\n' "$C_ACCENT" "$version" "$C_RESET"
printf '%b输入%b %bsudo cronctl%b %b打开菜单，或%b %bcronctl --help%b %b查看命令。%b\n' \
  "$C_DIM" "$C_RESET" "$C_BOLD" "$C_RESET" "$C_DIM" "$C_RESET" "$C_BOLD" "$C_RESET" "$C_DIM" "$C_RESET"
