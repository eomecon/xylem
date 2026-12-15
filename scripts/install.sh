#!/bin/sh
# Install the xylem CLI from GitHub, Gitee, or GitCode releases.
# Positional words can start the gateway after that install. Nothing here
# clones the repository or compiles Go on the user's machine.
#
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- v2.8.0
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- --repo gitee
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- --repo gitcode
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- gateway
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- gateway docker
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- --repo gitee gateway docker v2.8.0
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- update
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- update v2.10.2
#   curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- update gateway
#
# Arguments, in any order:
#   --repo <name>     download source: github (default), gitee, or gitcode
#   gateway           after installing the CLI, run `xylem gateway` in the
#                     background. The command prints the address, pid and log
#                     path, then returns, so this script exits too. Logs append
#                     to gateway.log in the config directory. `xylem update`
#                     restarts that process when the state file still matches.
#   docker            after installing the CLI, run `xylem docker`. That command
#                     builds the local image and starts the container in the
#                     background. `docker` alone and `gateway docker` are the
#                     same mode. `update` cannot be combined with `docker`.
#   update            after installing the CLI, run `xylem update gateway`.
#                     A version, if one was given, is passed through. `gateway`
#                     next to `update` does not start a second gateway. This
#                     script does not stop or remove containers.
#   <version>         release to install, e.g. v2.8.0 (default: latest)
#
# `gateway`, `docker`, and `update` are not version numbers. Unknown options exit.
# With none of those words, the script only installs the CLI.
#
# Environment variables:
#   XYLEM_VERSION      release to install (overrides the positional version)
#   XYLEM_INSTALL_DIR  directory for the binary (default: /usr/local/bin when
#                      writable, otherwise ~/.local/bin)
#   XYLEM_BASE_URL     mirror root that serves xylem_<os>_<arch>.tar.gz and
#                      checksums.txt; requires XYLEM_VERSION
#   XYLEM_REPO         owner/repo to download from (default: eomecon/xylem)
#   XYLEM_PORT         host port (default: 10178). Inside Docker the process
#                      still listens on 10178.
#   XYLEM_HOME         data directory (default: ~/.xylem). No config file is
#                      generated.
#   XYLEM_IMAGE        local image tag for docker mode (default: xylem-gateway:stable).
#                      Built locally and never pushed.
#   XYLEM_INSTALL_DRY_RUN
#                      non-empty and not 0: print mode, image, port, data, repo
#                      and version, then exit. No download, no install, no docker.
#
# The tarball is verified against the release's checksums.txt before anything is
# written to the install directory. Windows uses install.ps1 instead.
# This script never stops or removes containers. In particular it does not touch
# xylem-gateway-gateway-1, xylem-gateway-surrealdb-1, or xylem-kq-db.
set -eu

repo_name=""
version=""
want_gateway=0
want_docker=0
want_update=0
while [ $# -gt 0 ]; do
    case "$1" in
        --repo)
            [ $# -ge 2 ] || { echo "error: --repo 需要一个参数" >&2; exit 1; }
            repo_name="$2"
            [ -n "$repo_name" ] || { echo "error: --repo 需要一个参数" >&2; exit 1; }
            shift 2
            ;;
        --repo=*)
            repo_name="${1#--repo=}"
            [ -n "$repo_name" ] || { echo "error: --repo 需要一个参数" >&2; exit 1; }
            shift
            ;;
        gateway)
            want_gateway=1
            shift
            ;;
        docker)
            want_docker=1
            shift
            ;;
        update)
            want_update=1
            shift
            ;;
        -*)
            echo "error: 未知选项: $1" >&2
            exit 1
            ;;
        *)
            version="$1"
            shift
            ;;
    esac
done

say() { printf '%s\n' "$*"; }
ok()  { printf '[ok] %s\n' "$*"; }
err() { printf 'xylem: %s\n' "$*" >&2; }
die() { err "$*"; exit 1; }

verify_file() {
    _dir=$1
    _asset=$2
    _sums=$3
    if command -v sha256sum >/dev/null 2>&1; then
        _line=$(grep " ${_asset}\$" "$_sums" || true)
        [ -n "$_line" ] || die "checksums.txt 里没有 ${_asset}，已中止安装"
        (cd "$_dir" && printf '%s\n' "$_line" | sha256sum -c - >/dev/null) || die "校验和不匹配：下载的包与 release 不一致，已中止安装"
    elif command -v shasum >/dev/null 2>&1; then
        _expected=$(grep " ${_asset}\$" "$_sums" | awk '{print $1}')
        [ -n "$_expected" ] || die "checksums.txt 里没有 ${_asset}，已中止安装"
        _got=$(shasum -a 256 "$_dir/$_asset" | awk '{print $1}')
        [ "$_expected" = "$_got" ] || die "校验和不匹配：下载的包与 release 不一致，已中止安装"
    else
        die "没有 sha256sum / shasum，无法校验下载的包，已中止安装"
    fi
}

# Gateway and docker startup live in the xylem binary. This script only
# installs that binary and calls it, so the container recipe is not copied here.
start_local() {
    mkdir -p "$data" || die "无法创建数据目录 $data"
    say ""
    say "启动本机网关 http://127.0.0.1:${port}（后台，命令会返回）"
    say "数据目录: ${data}"
    # xylem gateway detaches the listener and returns. The script then exits.
    XYLEM_HOME="$data" XYLEM_CONFIG_DIR="$data" \
        "$install_dir/xylem" gateway --addr ":${port}" \
        || die "xylem gateway 失败"
}

start_docker() {
    XYLEM_HOME="$data" XYLEM_CONFIG_DIR="$data" XYLEM_BASE_URL="$base" \
        "$install_dir/xylem" docker --port "$port" --data "$data" --image "$image"
}

# The installed CLI restarts a recorded gateway. This script does not stop
# containers itself, and it does not start a gateway that was not running.
start_update() {
    say ""
    if [ -n "$version" ]; then
        say "执行 xylem update gateway v${version}"
        XYLEM_HOME="$data" XYLEM_CONFIG_DIR="$data" \
            "$install_dir/xylem" update gateway "v${version}" \
            || die "xylem update gateway 失败"
    else
        say "执行 xylem update gateway"
        XYLEM_HOME="$data" XYLEM_CONFIG_DIR="$data" \
            "$install_dir/xylem" update gateway \
            || die "xylem update gateway 失败"
    fi
}

version=${XYLEM_VERSION:-$version}
base=${XYLEM_BASE_URL:-}
install_dir=${XYLEM_INSTALL_DIR:-}
owner_repo=${XYLEM_REPO:-eomecon/xylem}
port=${XYLEM_PORT:-10178}
image=${XYLEM_IMAGE:-xylem-gateway:stable}

if [ -n "${XYLEM_HOME:-}" ]; then
    data=$XYLEM_HOME
elif [ -n "${HOME:-}" ]; then
    data=$HOME/.xylem
else
    die "需要 HOME 或 XYLEM_HOME 来确定数据目录"
fi

if [ -n "$repo_name" ]; then
    case "$repo_name" in
        github|gitee|gitcode) ;;
        *) die "unknown repo: $repo_name（可选 github、gitee、gitcode）" ;;
    esac
fi

if [ -n "$base" ] && [ -z "$version" ]; then
    die "XYLEM_BASE_URL 需要同时给 XYLEM_VERSION"
fi

if [ -n "$version" ]; then
    version=${version#v}
    [ -n "$version" ] || die "版本号为空"
    case $version in
        [0-9]*) ;;
        *) die "无效的版本号: $version" ;;
    esac
fi

case "$port" in
    *[!0-9]*) die "XYLEM_PORT 必须是 1 到 65535 的整数" ;;
    0*) die "XYLEM_PORT 必须是 1 到 65535 的整数" ;;
esac
if [ "$port" -gt 65535 ]; then
    die "XYLEM_PORT 必须是 1 到 65535 的整数"
fi

case "$image" in
    -*) die "XYLEM_IMAGE 不能以 - 开头" ;;
    *[!a-zA-Z0-9_./:@-]*) die "XYLEM_IMAGE 含有不支持的字符" ;;
esac

if [ "$want_update" -eq 1 ] && [ "$want_docker" -eq 1 ]; then
    die "update 与 docker 不能一起用"
fi
if [ "$want_update" -eq 1 ]; then
    mode=update
elif [ "$want_docker" -eq 1 ]; then
    mode=docker
elif [ "$want_gateway" -eq 1 ]; then
    mode=gateway
else
    mode=cli
fi

if [ -n "${XYLEM_INSTALL_DRY_RUN:-}" ] && [ "${XYLEM_INSTALL_DRY_RUN}" != "0" ]; then
    if [ "$mode" = "docker" ]; then
        image_shown=$image
    else
        image_shown=-
    fi
    say "mode=${mode}"
    say "image=${image_shown}"
    say "port=${port}"
    say "data=${data}"
    say "repo=${repo_name:-auto}"
    say "version=${version:-latest}"
    case "$mode" in
        cli) say "将只安装 CLI，不启动网关。" ;;
        gateway) say "将安装 CLI，并在后台启动本机网关（命令会返回）。" ;;
        docker) say "将安装 CLI，并用本地镜像在 Docker 中启动网关。" ;;
        update) say "将安装 CLI，然后执行 xylem update gateway。已指定的版本会传进去。脚本不停止容器。" ;;
    esac
    exit 0
fi

command -v curl >/dev/null 2>&1 || die "需要 curl"

# 未指定源时按地区自动选：中国大陆用 Gitee 镜像，其余用 GitHub。
if [ -z "$repo_name" ]; then
    say "Detecting location..."
    country=$(curl -s --max-time 3 https://ipinfo.io/country 2>/dev/null || echo "")
    if [ "$country" = "CN" ]; then
        repo_name="gitee"
        say "Location: China, using Gitee mirror"
    else
        repo_name="github"
        say "Location: ${country:-unknown}, using GitHub"
    fi
fi

case "$repo_name" in
    github|gitee|gitcode) ;;
    *) die "unknown repo: $repo_name（可选 github、gitee、gitcode）" ;;
esac

case $(uname -s) in
Darwin) os=darwin ;;
Linux) os=linux ;;
MINGW* | MSYS* | CYGWIN*)
  die "Windows 请用 PowerShell 安装：irm https://eomecon.com/xylem/install.ps1 | iex" ;;
*) die "不支持的系统: $(uname -s)（支持 macOS / Linux；Windows 用 install.ps1）" ;;
esac

case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "不支持的架构: $(uname -m)（支持 amd64 / arm64）" ;;
esac

if [ -z "$version" ]; then
    [ -z "$base" ] || die "XYLEM_BASE_URL 需要同时给 XYLEM_VERSION"
    case "$repo_name" in
        github)
            # /releases/latest 重定向带 tag，取最新版本不耗 API、不撞限流。
            version=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$owner_repo/releases/latest" | sed -n 's#.*/tag/##p')
            ;;
        gitee)
            version=$(curl -fsSL "https://gitee.com/api/v5/repos/$owner_repo/releases/latest" | sed -n 's/.*"tag_name":"\([^"]*\)".*/\1/p')
            ;;
        gitcode)
            version=$(curl -fsSL "https://gitcode.com/api/v5/repos/$owner_repo/releases/latest" | sed -n 's/.*"tag_name":"\([^"]*\)".*/\1/p')
            ;;
    esac
    [ -n "$version" ] || die "没有找到 $owner_repo 的 release；请显式给版本，例如 sh -s -- v2.8.0"
fi

version=${version#v}
[ -n "$version" ] || die "版本号为空"
case $version in
[0-9]*) ;;
*) die "无效的版本号: $version" ;;
esac

if [ -z "$base" ]; then
    case "$repo_name" in
        github)  base="https://github.com/$owner_repo/releases/download/v$version" ;;
        gitee)   base="https://gitee.com/$owner_repo/releases/download/v$version" ;;
        gitcode) base="https://gitcode.com/$owner_repo/releases/download/v$version" ;;
    esac
fi

asset="xylem_${os}_${arch}.tar.gz"

say "==> 安装 xylem（${os}/${arch}, v${version}）—— 网关 + CLI"
say "    ${base}/${asset}"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/xylem-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

curl -fsSL --retry 3 -o "$tmp/$asset" "$base/$asset" || die "下载失败: $base/$asset（来源 $repo_name）"
curl -fsSL --retry 3 -o "$tmp/checksums.txt" "$base/checksums.txt" || die "下载校验和失败: $base/checksums.txt"
verify_file "$tmp" "$asset" "$tmp/checksums.txt"
ok "校验和通过"

tar -xzf "$tmp/$asset" -C "$tmp" || die "解压失败: $asset"
[ -f "$tmp/xylem" ] || die "压缩包内没有 xylem"

if [ -z "$install_dir" ]; then
    if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
        install_dir=/usr/local/bin
    else
        install_dir=$HOME/.local/bin
    fi
fi
mkdir -p "$install_dir" || die "无法创建 $install_dir"

if command -v install >/dev/null 2>&1; then
    install -m 0755 "$tmp/xylem" "$install_dir/xylem" || die "无法写入 $install_dir/xylem"
else
    cp "$tmp/xylem" "$install_dir/xylem" || die "无法写入 $install_dir/xylem"
    chmod 0755 "$install_dir/xylem" || die "无法 chmod $install_dir/xylem"
fi
ok "已安装: $install_dir/xylem"
"$install_dir/xylem" version >/dev/null 2>&1 && ok "版本: $("$install_dir/xylem" version)"

case :$PATH: in
*:$install_dir:*) ;;
*)
    say ""
    say "[!] $install_dir 不在 PATH 中，把下面一行加到 ~/.zshrc 或 ~/.bashrc："
    # 这行是要被复制的，$PATH 必须保持字面量。
    # shellcheck disable=SC2016
    say "    export PATH=\"$install_dir:\$PATH\""
    ;;
esac

case "$mode" in
    cli)
        say ""
        say "安装完成，这样打开："
        say ""
        say "    xylem serve      # 前台启动网关（开发用，不记状态）"
        say "    xylem gateway    # 后台启动网关，命令返回；日志在配置目录 gateway.log"
        say "    xylem docker     # 用本地镜像在 Docker 中后台启动，命令返回"
        say "    xylem tui        # 交互式界面：选择 Agent 与模型，写入配置"
        say "    xylem status     # 查看网关状态、可用模型、各 Agent 当前配置"
        say "    xylem setup --agent codex --model auto   # 非交互写入"
        say ""
        say "网关地址默认 http://127.0.0.1:10178，可用 XYLEM_GATEWAY_URL 覆盖。"
        ;;
    gateway)
        start_local
        ;;
    docker)
        start_docker
        ;;
    update)
        start_update
        ;;
esac
