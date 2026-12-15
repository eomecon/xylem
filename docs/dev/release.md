# 发布

## 版本号

三段式 `MAJOR.MINOR.PATCH`（如 `v2.6.0`），遵循 SemVer。

| 段 | 什么时候动 | 例子 |
|---|---|---|
| MAJOR | 3.0 起：不兼容改动（2.x 期间不升 MAJOR，破坏性变更走 MINOR） | `2.x.x` → `3.0.0` |
| MINOR | 新增用户可见的能力（新入口、新 agent、新配置项）；2.x 期间含破坏性变更 | `2.6.0` → `2.7.0` |
| PATCH | 修复：原来给错结果的地方现在给对 | `2.6.0` → `2.6.1` |

判断顺序永远是自上而下：先问要不要动 MAJOR，再问 MINOR，再问 PATCH。三段都相同的发布没有意义——那种情况直接
把改动攒进下一个版本，不要发。

**只动了构建段的东西，默认不发版本。** 文档、CI 配置、测试基建、工具链这类改动
不值得单独成版——攒着，下次有功能或修复的时候一起走。若确需标记构建次数，用
semver 的 build metadata（如 `v2.6.0+build.3`），不进排序比较。

**版本号不要跳着长**：一次发布只进一段。要发 `2.7.0` 就不要在同一批里发 `2.7.1`——
把改动攒起来。

**比较逻辑已经是通用的**：`internal/cli/update.go` 的 `versionParts` 按 `.` 拆成任意多段数字，
三段版本不需要改代码就能正确比较。

> **历史**：本仓曾使用四段号 `MAJOR.MINOR.PATCH.BUILD`（如 `v2.5.1.0`），自 2.6.0 起停用，
> 改三段号。四段号不是合法 semver，且 module path 无 `/v2` 导致 `go get` 无法正确解析。

## 版本线（2026-12-09 修订）

- **2.x = 稳定前开发线。** 不承诺向后兼容；破坏性变更通过 MINOR 体现（例如 2.5 → 2.6 可以直接改 HTTP 接口、配置字段或 CLI 参数）。
- **3.0.0 = 第一个稳定版。** 自 3.0.0 起守 SemVer：只有破坏性变更才升 MAJOR。
- 四段号 `MAJOR.MINOR.PATCH.BUILD` 自 2.6.0 起停用，改三段号 `MAJOR.MINOR.PATCH`。
- 判断顺序不变：自上而下，一次发布只进一段。

## 版本线（2026-12-15 再订）

从 `2.10.0` 起，到 `3.0.0` 之前，中间那段停在 `10`。每次真正发出去的更新只加最后一段：`2.10.1`、`2.10.2`，再到 `2.10.10`、`2.10.100`。不补零，不用 `2.10.01`。`2.x` 仍不承诺兼容，拆掉能力也进最后一段，不为它升中间那段。中间那段要等这一代结束再动，稳定线是 `3.0.0`。一次发布只进一段。上面表里「2.x 的破坏性变更走 MINOR」从这一版起让位给本段。

## 待定：Go module 形态（推迟到 3.0 规划时决定）

现状记录，供届时判断：

- `go.mod` 的 module path 是 `github.com/eomecon/xylem`，**没有 `/v2` 后缀**
- 四段 tag（如 `v2.5.1.0`）不是合法 semver
- 实测：`go list -m github.com/eomecon/xylem@v2.5.1.0` 会解析成伪版本 `v1.0.1-0.2026…`，而不是该 tag
- 切三段号后，因为 module path 没有 `/v2`，`go get` 会直接报「module path must match major version」

因此 2.x 期间本仓**明确不作为 Go module 分发**，只提供二进制、容器镜像与安装脚本。若 3.0 需要对外以库的形式分发，届时 module path 需改为 `github.com/eomecon/xylem/v3`，tag 用三段 `v3.0.0`。

## 流程

CHANGELOG 条目在**功能 PR 里**就写好了（写进 `[未发布]` 段，见 `docs/dev/workflow.md`
「CHANGELOG 条目跟着功能 PR 走」）。发版这一步**只做改名**，不写内容：

```bash
# 1) 把 CHANGELOG.md 的 [未发布] 改名为新版本段（加日期），中英两份都改
git add CHANGELOG.md docs/en/CHANGELOG.md
git commit -m "chore(release): vX.Y.Z"

# 2) 打 tag 并推送（tag 触发 release workflow）
git tag -a vX.Y.Z -m "vX.Y.Z: <一句话主题>"
git push origin main && git push origin vX.Y.Z

# 3) 等 Actions 完成，再补发布正文
gh release edit vX.Y.Z --notes-file notes.md
```

发版前确认 `[未发布]` 段里的条目确实都进了这一版。不该单独成版的改动（纯文档、CI、测试基建）本来就不写进
`[未发布]`，而是攒到下一个有功能或修复的版本一起走。

## 制品

`.github/workflows/release.yml` 交叉编译 darwin/linux/windows × amd64/arm64，产出：

```text
xylem_darwin_arm64.tar.gz
xylem_darwin_amd64.tar.gz
xylem_linux_arm64.tar.gz
xylem_linux_amd64.tar.gz
xylem_windows_amd64.tar.gz
xylem_windows_arm64.tar.gz
checksums.txt
```

版本号通过 `-ldflags "-X github.com/eomecon/xylem/internal/version.Version=${tag}"` 注入
（`internal/cli.Version()` 转发该值），`xylem version` 输出应与 tag 一致。

## 镜像与官网

GitHub 的 release workflow 只产出 GitHub Release。Gitee / GitCode 镜像与官网安装脚本
用一条命令补齐（幂等，可重复跑）：

```bash
./scripts/upload-release.sh <version>   # 例：./scripts/upload-release.sh 2.8.0
```

它做三件事：

1. GitHub：已有 release 就补传制品，没有就建；
2. Gitee：`?access_token=` 走 `/attach_files` 传制品（缺的才传）；
3. 官网：把 `scripts/install.sh`、`scripts/install.ps1` 同步进 `eomecon/website` 仓的
   `public/xylem/` 并 push，EdgeOne Pages 自动部署。

**上传前会先校验 `dist/`**：脚本拿 GitHub 上这一版的 `checksums.txt` 跟本地比对，
不一致就整目录重下，再用 `sha256sum -c` 逐个核对，对不上就拒绝上传。这条是因为
v2.10.0 发版时本地留着一份 v0.5.0 时代的 `dist/`，脚本照旧直接上传，把正确制品在
GitHub / Gitee / GitCode 上全盖成了旧二进制。**镜像不会自动纠正**：Gitee 与 GitCode
对同名附件是"存在即跳过"，制品被传错后必须手动删旧的再传：

```bash
# Gitee：列出附件 id 后逐个删
curl -s "https://gitee.com/api/v5/repos/eomecon/xylem/releases/<release-id>/attach_files?access_token=<token>"
curl -s -X DELETE "https://gitee.com/api/v5/repos/eomecon/xylem/releases/<release-id>/attach_files/<file-id>?access_token=<token>"
# GitCode：按 asset-id 删（--yes 跳过确认）
gitcode release view v2.10.0 -R eomecon/xylem --json
gitcode release delete-asset v2.10.0 <asset-id> -R eomecon/xylem --yes
```

脚本现在自己会做这件事：按远端附件的**大小**与本地比对，不一致就删了重传；`--check`
只对账不上传，不一致退出 1。

### 两家镜像凭据与传输方式

| 平台 | 传输 | 凭据来源 |
|---|---|---|
| Gitee | REST v5（`gitee.com/api/v5`，curl，**无需 CLI**） | `GITEE_TOKEN`，本地则读 `~/.config/gitee/credentials.yml` |
| GitCode | 官方 `gitcode` CLI（公开 v5 API 不返回 release / 附件 id） | `GC_CONFIG_DIR` 下的登录态，本地默认 `~/.config/gc` |
| 官网 `eomecon/website` | `git clone/push`（`x-access-token`） | `WEBSITE_PAT`，本地退回 `gh auth token` |

GitHub Actions 的托管 runner **装不了 `gitcode`**：`gitcode.com/gitcode-cli/cli` 对
`go install` 返回 403，`gitcode-cli/cli` 也没有 release 制品，GitHub 镜像仓的 `go.mod`
声明的又是 `gitcode.com/...` 路径（module path 不匹配）。但它的源码能 `git clone` 也能
`go build`，所以 `mirror.yml` 在 runner 上现场编译一份（锁定 commit `3e0d9fb`），用
`GC_TOKEN` 环境变量认证 —— 不需要自托管 runner。

### 镜像仓的代码怎么同步

本地仓**只有一个 remote**：`origin`（GitHub）。Gitee 与 GitCode 的代码、制品、README
全部由 `mirror.yml` 推送，本地不需要（也不再有）`gitee` / `gitcode` 两个 remote，避免
"两处都得记得推"。

流程在 CI 里按顺序走三步，顺序不能反：

1. `scripts/upload-release.sh` —— 制品（Gitee REST / GitCode CLI）
2. `scripts/sync-code.sh` —— `git push --force` 本次提交到两个镜像（`--force` 是因为镜像
   头上带着自己的 README 提交），顺带推 tag
3. `scripts/publish-readme.sh` —— 把该平台自己的 README 提交回去；直接推代码会把英文
   `README.md` 盖上去

触发方式：release 完成自动触发；手动补跑 `make mirror-trigger`（= `gh workflow run mirror.yml`）。

结果：三个仓的**代码**同一 commit，镜像仓 head 比 GitHub 多一条「适配本站的 README」提交。

### 凭据怎么给多个仓库用

`eomecon` 是**用户账号**，不是组织 —— GitHub 的用户账号没有"账号级 secret"，只有组织
才支持 `gh secret set NAME --org <org> --visibility all`。所以现在两种做法：

1. **复制到每个仓库**（现在这样）：`scripts/sync-repo-secrets.sh --all` 会把
   `GITEE_TOKEN`、`GITCODE_TOKEN` 写到账号下所有仓库，`WEBSITE_PAT` 只写给需要推官网的
   仓库。**token 轮换后重跑一次**，新建的仓库也重跑一次就补齐。
   ```bash
   ./scripts/sync-repo-secrets.sh --all --dry-run          # 先看会动哪些仓库
   ./scripts/sync-repo-secrets.sh --all                    # 写 GITEE/GITCODE
   ./scripts/sync-repo-secrets.sh --repos xylem --secrets WEBSITE_PAT
   ```
2. **把账号转成组织**（Settings → Account → Convert account to organization）：仓库路径
   `eomecon/x` 不变，之后一份 org secret 全仓继承，不用再复制。转换不可逆，账号类型、
   计费、PAT 归属都会变，属于一次性决定。

注意 token 只能放 **Secrets**，不能放 **Variables**：Variables 在 workflow 里以
`vars.*` 明文可读，公开仓库任何人都能看到，密钥写进去等于公开。

`WEBSITE_PAT` 目前是个人 token（权限很宽），只发给了 `xylem` 一个仓库。更稳的做法是建
一个**限定 `eomecon/website` 的 fine-grained PAT**（Contents: read/write）替换它，这样
即使某个 workflow 被投毒，拿到的也只是官网仓的写权限。
GitHub 上的制品由 tag 的 release workflow 生成：传错后 `gh run rerun <run-id>` 重跑
那次 tag 的运行即可重新构建并覆盖（`workflow_dispatch` 不行，它的版本号会变成 `0.0.0-dev`）。

官网地址是 **`https://eomecon.com/xylem/install.sh`**（脚本支持 `--repo github|gitee|gitcode`，
不指定按地区自动选）。README、发布正文、`.github/RELEASE_NOTES_TEMPLATE.md` 的安装段都用这个地址，
不要再写 `raw.githubusercontent.com`。

> 官网仓里的 `public/xylem/install.sh` 是拷贝、不是软链；改了 `scripts/install.sh` 一定要跑
> `upload-release.sh` 或手动同步，否则官网版本会落后。

## 发布正文

六段式模板见 [`.github/RELEASE_NOTES_TEMPLATE.md`](../../.github/RELEASE_NOTES_TEMPLATE.md)：

1. 亮点
2. 新增
3. 修复
4. 破坏性变更
5. 升级
6. 校验

自动分类规则见 [`.github/release.yml`](../../.github/release.yml)。

正文支持 Markdown，变更清单末行请链到冻结的 CHANGELOG，而不是 main：

```markdown
- 详细条目见 [CHANGELOG.md 的 2.6.0 段](https://github.com/eomecon/xylem/blob/v2.6.0/CHANGELOG.md#260---2026-12-07)
```

锚点由标题生成：小写、去标点（方括号、点）、空格转连字符。三段版本的锚点就是
`260---<日期>`（两个点各变成一个连字符）。不确定时先核对：

```bash
curl -sL https://github.com/eomecon/xylem/blob/vX.Y.Z/CHANGELOG.md | grep 'id="user-content-'
```

## 验证发布

```bash
XYLEM_VERSION=vX.Y.Z XYLEM_INSTALL_DIR=/tmp/verify bash scripts/install.sh
/tmp/verify/xylem version          # 应等于 X.Y.Z
gh release view vX.Y.Z --json assets --jq '.assets[].name'
```

`releases/latest/download/...` 有 1–2 分钟 CDN 延迟，刚发布后若装到旧版属正常现象。
