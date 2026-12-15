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
#
# Arguments, in any order:
#   --repo <name>     download source: github (default), gitee, or gitcode
#   gateway           after installing the CLI, run `xylem serve` in the foreground
#   docker            after installing the CLI, build a local image from the
#                     Linux release binary and run the gateway in Docker.
#                     `docker` alone and `gateway docker` are the same mode.
#   <version>         release to install, e.g. v2.8.0 (default: latest)
#
# `gateway` and `docker` are not version numbers. Unknown options exit.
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
mode=cli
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
            [ "$mode" = "docker" ] || mode=gateway
            shift
            ;;
        docker)
            mode=docker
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

# Listen check only. This does not bind the port and does not signal any process.
port_listening() {
    _port=$1
    if command -v ss >/dev/null 2>&1; then
        if ss -ltn 2>/dev/null | awk -v p="$_port" '
            $1 == "LISTEN" {
                n = split($4, a, ":")
                if (a[n] == p) found = 1
            }
            END { exit(found ? 0 : 1) }
        '; then
            return 0
        fi
        return 1
    fi
    if command -v python3 >/dev/null 2>&1; then
        if python3 -c '
import socket, sys
port = int(sys.argv[1])
def open_on(host):
    family = socket.AF_INET6 if ":" in host else socket.AF_INET
    s = socket.socket(family)
    s.settimeout(0.2)
    try:
        return s.connect_ex((host, port)) == 0
    except OSError:
        return False
    finally:
        s.close()
sys.exit(0 if open_on("127.0.0.1") or open_on("::1") else 1)
' "$_port"; then
            return 0
        fi
        return 1
    fi
    die "无法检查端口 ${_port} 是否被占用（需要 ss 或 python3）。已退出，没有启动网关，也没有改动容器。"
}

ensure_port_free() {
    if port_listening "$1"; then
        die "端口 ${1} 已被占用。已退出，没有停止或删除任何容器。"
    fi
}

refuse_protected_name() {
    case "$1" in
        xylem-gateway-gateway-1|xylem-gateway-surrealdb-1|xylem-kq-db)
            die "内部错误：拒绝操作受保护的容器 ${1}"
            ;;
    esac
}

prepare_linux_binary() {
    _ctx=$1
    if [ "$os" = "linux" ] && [ -f "$tmp/xylem" ]; then
        cp "$tmp/xylem" "$_ctx/xylem"
        chmod 0755 "$_ctx/xylem"
        return 0
    fi
    _linux_asset="xylem_linux_${arch}.tar.gz"
    curl -fsSL --retry 3 -o "$_ctx/$_linux_asset" "$base/$_linux_asset" || die "下载失败: $base/$_linux_asset（来源 $repo_name）"
    if [ ! -f "$tmp/checksums.txt" ]; then
        curl -fsSL --retry 3 -o "$tmp/checksums.txt" "$base/checksums.txt" || die "下载校验和失败: $base/checksums.txt"
    fi
    verify_file "$_ctx" "$_linux_asset" "$tmp/checksums.txt"
    tar -xzf "$_ctx/$_linux_asset" -C "$_ctx" || die "解压失败: $_linux_asset"
    rm -f "$_ctx/$_linux_asset"
    [ -f "$_ctx/xylem" ] || die "Linux 发布包内没有 xylem"
    chmod 0755 "$_ctx/xylem"
}

start_local() {
    ensure_port_free "$port"
    mkdir -p "$data" || die "无法创建数据目录 $data"
    say ""
    say "启动本机网关 http://127.0.0.1:${port}"
    say "数据目录: ${data}"
    case "$tmp" in
        *xylem-install.*) rm -rf "$tmp" ;;
        *) die "内部错误：临时目录异常，没有启动网关。" ;;
    esac
    trap - EXIT HUP INT TERM
    XYLEM_HOME="$data" XYLEM_CONFIG_DIR="$data" \
        exec "$install_dir/xylem" serve --addr ":${port}"
}

start_docker() {
    command -v docker >/dev/null 2>&1 || die "docker 模式需要 docker 命令。没有找到，已退出，没有启动容器。"
    docker info >/dev/null 2>&1 || die "docker 守护进程没有响应。已退出，没有构建镜像，也没有改动容器。"
    ensure_port_free "$port"
    refuse_protected_name "$container_name"
    if docker ps -a --format '{{.Names}}' | grep -Fxq "$container_name"; then
        die "已有名为 ${container_name} 的容器。已退出，没有删除或停止任何容器。"
    fi
    ctx=$(mktemp -d "${TMPDIR:-/tmp}/xylem-docker.XXXXXX")
    trap 'rm -rf "$tmp" "$ctx"' EXIT HUP INT TERM
    prepare_linux_binary "$ctx"
    cat > "$ctx/Dockerfile" << 'EOF'
FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY xylem /usr/local/bin/xylem
RUN chmod 0755 /usr/local/bin/xylem
ENTRYPOINT ["xylem"]
CMD ["serve", "--addr", ":10178"]
EOF
    say "本地构建 ${image}（Linux 发布包里的静态二进制，不推送）"
    if ! docker build -t "$image" "$ctx"; then
        die "本地构建镜像失败。没有推送镜像，也没有删除已有容器。"
    fi
    mkdir -p "$data" || die "无法创建数据目录 $data"
    uid=$(id -u) || die "无法取得宿主 uid，已退出，没有启动容器。"
    gid=$(id -g) || die "无法取得宿主 gid，已退出，没有启动容器。"
    say "启动容器 ${container_name}：宿主端口 ${port} -> 容器 10178，数据 ${data} -> /home/xylem/.xylem"
    if ! docker run -d \
        --name "$container_name" \
        --restart unless-stopped \
        --user "${uid}:${gid}" \
        -e HOME=/home/xylem \
        -e XYLEM_CONFIG_DIR=/home/xylem/.xylem \
        -p "${port}:10178" \
        -v "${data}:/home/xylem/.xylem" \
        "$image"; then
        die "docker run 失败。没有删除或停止任何容器。"
    fi
    ok "网关已在容器中运行: http://127.0.0.1:${port}"
    say "镜像: ${image}（仅本机，未推送）"
    say "日志: docker logs -f ${container_name}"
}

version=${XYLEM_VERSION:-$version}
base=${XYLEM_BASE_URL:-}
install_dir=${XYLEM_INSTALL_DIR:-}
owner_repo=${XYLEM_REPO:-eomecon/xylem}
port=${XYLEM_PORT:-10178}
image=${XYLEM_IMAGE:-xylem-gateway:stable}
container_name=xylem-gateway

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
        gateway) say "将安装 CLI，并用本机二进制启动网关。" ;;
        docker) say "将安装 CLI，并用本地镜像在 Docker 中启动网关。" ;;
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
        say "    xylem serve      # 启动网关（默认 :10178）"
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
esac
