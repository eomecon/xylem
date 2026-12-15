# Xylem installer for Windows — single binary, plus optional gateway startup.
#   irm https://eomecon.com/xylem/install.ps1 | iex
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 gateway
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 gateway docker
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 --repo gitee docker v2.8.0
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 update
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 update v2.10.2
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 update gateway
#   & ([scriptblock]::Create((irm https://eomecon.com/xylem/install.ps1))) docker
#
# `irm | iex` runs in the caller's scope and cannot take these words.
# Save the script, or invoke the downloaded text as a scriptblock, to pass them.
#
# Positional words, any order (same as install.sh):
#   --repo <name>     github (default on Windows), gitee, or gitcode
#   gateway           after installing the CLI, run `xylem gateway` in the
#                     background. The command returns. Logs append to gateway.log
#                     in the config directory. Windows cannot confirm a process
#                     command line, so `xylem update` does not stop that process
#                     by pid: it upgrades the binary and says to restart manually.
#   docker            after installing the CLI, run `xylem docker`. That command
#                     builds the local image and starts the container. `docker`
#                     alone and `gateway docker` are the same. This does not clone
#                     the repo and does not compile Go. `update` cannot be
#                     combined with `docker`.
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
#   XYLEM_VERSION      pin a version, e.g. v2.8.0 (default: latest). The value
#                      `latest` is also accepted here.
#   XYLEM_INSTALL_DIR  install directory (default: %LOCALAPPDATA%\xylem\bin)
#   XYLEM_BASE_URL     mirror root; requires a version
#   XYLEM_REPO         owner/repo (default: eomecon/xylem)
#   XYLEM_PORT         host port (default: 10178). The container listens on 10178.
#   XYLEM_HOME         data directory (default: %USERPROFILE%\.xylem). No config
#                      file is generated.
#   XYLEM_IMAGE        local image tag (default: xylem-gateway:stable). Not pushed.
#   XYLEM_INSTALL_DRY_RUN
#                      non-empty and not 0: print the plan and exit. No download,
#                      no install, no docker.
#
# Windows has no POSIX uid/gid. `xylem docker` says so and omits --user. It does
# not invent a uid.
# This script never stops or removes containers. In particular it does not touch
# xylem-gateway-gateway-1, xylem-gateway-surrealdb-1, or xylem-kq-db.
#
# The release archive is unpacked with tar.exe, which ships with Windows 10 1803+
# (bsdtar). No administrator rights are needed for the CLI install.

$ErrorActionPreference = "Stop"

function Say($msg) { Write-Host $msg }
function Ok($msg)  { Write-Host "[ok] $msg" -ForegroundColor Green }
function Fail($msg) { Write-Host "[!!] $msg" -ForegroundColor Red; exit 1 }

$RepoName = ""
$VersionArg = ""
$WantGateway = $false
$WantDocker = $false
$WantUpdate = $false
$i = 0
while ($i -lt $args.Count) {
    $a = [string]$args[$i]
    if ($a -eq "--repo") {
        if ($i + 1 -ge $args.Count) { Fail "--repo 需要一个参数" }
        $RepoName = [string]$args[$i + 1]
        if (-not $RepoName) { Fail "--repo 需要一个参数" }
        $i += 2
        continue
    }
    if ($a.StartsWith("--repo=")) {
        $RepoName = $a.Substring(7)
        if (-not $RepoName) { Fail "--repo 需要一个参数" }
        $i += 1
        continue
    }
    if ($a -eq "gateway") {
        $WantGateway = $true
        $i += 1
        continue
    }
    if ($a -eq "docker") {
        $WantDocker = $true
        $i += 1
        continue
    }
    if ($a -eq "update") {
        $WantUpdate = $true
        $i += 1
        continue
    }
    if ($a.StartsWith("-")) {
        Fail "未知选项: $a"
    }
    $VersionArg = $a
    $i += 1
}

if ($env:XYLEM_VERSION) { $VersionArg = $env:XYLEM_VERSION }
if ($VersionArg -eq "latest") { $VersionArg = "" }
if ($VersionArg) {
    if ($VersionArg.StartsWith("v")) { $VersionArg = $VersionArg.Substring(1) }
    if (-not $VersionArg -or $VersionArg -notmatch '^[0-9]') {
        Fail "无效的版本号: $VersionArg"
    }
}

if ($RepoName -and $RepoName -notin @("github", "gitee", "gitcode")) {
    Fail "unknown repo: $RepoName（可选 github、gitee、gitcode）"
}

$OwnerRepo = if ($env:XYLEM_REPO) { $env:XYLEM_REPO } else { "eomecon/xylem" }
$BaseUrl = if ($env:XYLEM_BASE_URL) { $env:XYLEM_BASE_URL.TrimEnd("/") } else { "" }
if ($BaseUrl -and -not $VersionArg) { Fail "XYLEM_BASE_URL 需要同时给 XYLEM_VERSION" }

$PortText = if ($env:XYLEM_PORT) { $env:XYLEM_PORT } else { "10178" }
if ($PortText -notmatch '^[1-9][0-9]*$' -or [int64]$PortText -gt 65535) {
    Fail "XYLEM_PORT 必须是 1 到 65535 的整数"
}
$Port = [int]$PortText

$Image = if ($env:XYLEM_IMAGE) { $env:XYLEM_IMAGE } else { "xylem-gateway:stable" }
if ($Image.StartsWith("-") -or $Image -notmatch '^[A-Za-z0-9_./:@-]+$') {
    Fail "XYLEM_IMAGE 不能以 - 开头，且只能包含镜像标签里常见的字符"
}

if ($WantUpdate -and $WantDocker) { Fail "update 与 docker 不能一起用" }
if ($WantUpdate) {
    $Mode = "update"
} elseif ($WantDocker) {
    $Mode = "docker"
} elseif ($WantGateway) {
    $Mode = "gateway"
} else {
    $Mode = "cli"
}

if ($env:XYLEM_HOME) {
    $Data = $env:XYLEM_HOME
} elseif ($env:USERPROFILE) {
    $Data = Join-Path $env:USERPROFILE ".xylem"
} elseif ($env:HOME) {
    $Data = Join-Path $env:HOME ".xylem"
} else {
    Fail "需要 USERPROFILE、HOME 或 XYLEM_HOME 来确定数据目录"
}

$Dry = $env:XYLEM_INSTALL_DRY_RUN
if ($Dry -and $Dry -ne "0") {
    $ImageShown = if ($Mode -eq "docker") { $Image } else { "-" }
    $RepoShown = if ($RepoName) { $RepoName } else { "github" }
    $VersionShown = if ($VersionArg) { $VersionArg } else { "latest" }
    Write-Output "mode=$Mode"
    Write-Output "image=$ImageShown"
    Write-Output "port=$Port"
    Write-Output "data=$Data"
    Write-Output "repo=$RepoShown"
    Write-Output "version=$VersionShown"
    switch ($Mode) {
        "cli" { Write-Output "将只安装 CLI，不启动网关。" }
        "gateway" { Write-Output "将安装 CLI，并在后台启动本机网关（命令会返回）。" }
        "docker" { Write-Output "将安装 CLI，并用本地镜像在 Docker 中启动网关。" }
        "update" { Write-Output "将安装 CLI，然后执行 xylem update gateway。已指定的版本会传进去。脚本不停止容器。" }
    }
    exit 0
}

$InstallDir = if ($env:XYLEM_INSTALL_DIR) { $env:XYLEM_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "xylem\bin" }

function Resolve-LatestTag([string]$Forge, [string]$Owner) {
    $api = switch ($Forge) {
        "gitee" { "https://gitee.com/api/v5/repos/$Owner/releases/latest" }
        "gitcode" { "https://gitcode.com/api/v5/repos/$Owner/releases/latest" }
        default { Fail "无法解析 latest：$Forge" }
    }
    try {
        $resp = Invoke-RestMethod -Uri $api -UseBasicParsing
    } catch {
        Fail "没有找到 ${Owner} 的 release；请显式给版本，例如 v2.8.0"
    }
    $tag = [string]$resp.tag_name
    if (-not $tag) { Fail "没有找到 ${Owner} 的 release；请显式给版本，例如 v2.8.0" }
    return $tag
}

function Get-ReleasePrefix([string]$Forge, [string]$VersionNumber) {
    if ($BaseUrl) { return $BaseUrl }
    $name = if ($Forge) { $Forge } else { "github" }
    switch ($name) {
        "github" {
            if (-not $VersionNumber) { return "https://github.com/$OwnerRepo/releases/latest/download" }
            return "https://github.com/$OwnerRepo/releases/download/v$VersionNumber"
        }
        "gitee" {
            $tag = if ($VersionNumber) { "v$VersionNumber" } else { Resolve-LatestTag "gitee" $OwnerRepo }
            return "https://gitee.com/$OwnerRepo/releases/download/$tag"
        }
        "gitcode" {
            $tag = if ($VersionNumber) { "v$VersionNumber" } else { Resolve-LatestTag "gitcode" $OwnerRepo }
            return "https://gitcode.com/$OwnerRepo/releases/download/$tag"
        }
        default { Fail "unknown repo: $name（可选 github、gitee、gitcode）" }
    }
}

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    "AMD64" { "amd64" }
    "ARM64" { "arm64" }
    default { Fail "不支持的架构: $($env:PROCESSOR_ARCHITECTURE)（支持 amd64 / arm64）" }
}

$prefix = Get-ReleasePrefix $RepoName $VersionArg
$asset = "xylem_windows_$arch.tar.gz"
$url = "$prefix/$asset"
$sumsUrl = "$prefix/checksums.txt"
$VersionLabel = if ($VersionArg) { "v$VersionArg" } else { "latest" }

Say "==> 安装 xylem（windows/$arch, $VersionLabel）—— 网关 + CLI"
Say "    $url"

$work = Join-Path $env:TEMP ("xylem-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $work -Force | Out-Null
$target = Join-Path $InstallDir "xylem.exe"
try {
    $archive = Join-Path $work $asset
    try {
        Invoke-WebRequest -Uri $url -OutFile $archive -UseBasicParsing
    } catch {
        Fail "下载失败: $($_.Exception.Message)"
    }

    $sumsFile = Join-Path $work "checksums.txt"
    try {
        Invoke-WebRequest -Uri $sumsUrl -OutFile $sumsFile -UseBasicParsing
    } catch {
        Fail "下载校验和失败: $($_.Exception.Message)"
    }
    $expected = $null
    foreach ($line in Get-Content $sumsFile) {
        $parts = ($line.Trim() -split '\s+')
        if ($parts.Count -ge 2 -and $parts[-1].TrimStart('*') -eq $asset) {
            $expected = $parts[0].ToLower()
        }
    }
    if (-not $expected) { Fail "checksums.txt 里没有 $asset，已中止安装" }
    $got = (Get-FileHash -Path $archive -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $expected) { Fail "校验和不匹配：下载的包与 release 不一致，已中止安装" }
    Ok "校验和通过"

    try {
        tar -xzf $archive -C $work
    } catch {
        Fail "解包失败（需要 Windows 10 1803+ 自带的 tar.exe）: $($_.Exception.Message)"
    }

    $exe = Join-Path $work "xylem.exe"
    if (-not (Test-Path $exe)) { Fail "压缩包中缺少 xylem.exe" }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    if (Test-Path $target) {
        $stamp = Get-Date -Format "yyyyMMddHHmmss"
        Move-Item $target "$target.bak-$stamp" -Force
    }
    Copy-Item $exe $target -Force

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (-not $userPath) { $userPath = "" }
    if (($userPath -split ";") -notcontains $InstallDir) {
        $newPath = if ($userPath.TrimEnd(";")) { "$($userPath.TrimEnd(';'));$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        Say "[ok] 已把 $InstallDir 加入用户 PATH（新开终端生效）"
    }

    Ok "已安装: $target"
} finally {
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}

if ($Mode -eq "cli") {
    Say ""
    Say "下一步:"
    Say "  xylem version                       # 确认版本"
    Say "  xylem serve                         # 前台启动网关（开发用，不记状态）"
    Say "  xylem gateway                       # 后台启动网关，命令返回；日志在配置目录 gateway.log"
    Say "  xylem docker                        # 用本地镜像在 Docker 中启动网关"
    Say "  xylem                              # TUI：选择 Agent 与模型"
    exit 0
}

if ($Mode -eq "gateway") {
    New-Item -ItemType Directory -Path $Data -Force | Out-Null
    Say ""
    Say "启动本机网关 http://127.0.0.1:$Port（后台，命令会返回）"
    Say "数据目录: $Data"
    $env:XYLEM_HOME = $Data
    $env:XYLEM_CONFIG_DIR = $Data
    & $target gateway --addr ":$Port"
    if ($LASTEXITCODE -ne 0) { Fail "xylem gateway 退出码 $LASTEXITCODE" }
    exit 0
}

if ($Mode -eq "update") {
    $env:XYLEM_HOME = $Data
    $env:XYLEM_CONFIG_DIR = $Data
    if ($VersionArg) {
        Say ""
        Say "执行 xylem update gateway v$VersionArg"
        & $target update gateway "v$VersionArg"
    } else {
        Say ""
        Say "执行 xylem update gateway"
        & $target update gateway
    }
    if ($LASTEXITCODE -ne 0) { Fail "xylem update gateway 退出码 $LASTEXITCODE" }
    exit 0
}

$env:XYLEM_HOME = $Data
$env:XYLEM_CONFIG_DIR = $Data
$env:XYLEM_BASE_URL = $prefix
& $target docker --port $Port --data $Data --image $Image
if ($LASTEXITCODE -ne 0) { Fail "xylem docker 退出码 $LASTEXITCODE" }
