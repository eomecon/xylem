package i18n

import (
	"fmt"
	"os"
	"strings"
)

// supported languages
const (
	Zh = "zh"
	En = "en"
)

var current = ""

// Lang returns the current language (zh / en).
func Lang() string {
	if current == "" {
		current = Detect()
	}
	return current
}

// SetLang explicitly sets the language, ignoring unrecognized values.
func SetLang(lang string) bool {
	l := normalize(lang)
	if l == "" {
		return false
	}
	current = l
	return true
}

// Normalize maps input to zh / en, returning "" when unrecognized.
func Normalize(lang string) string { return normalize(lang) }

func normalize(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case l == "":
		return ""
	case strings.HasPrefix(l, "zh"), l == "cn", l == "chinese", l == "中文":
		return Zh
	case strings.HasPrefix(l, "en"), l == "english", l == "英文":
		return En
	}
	return ""
}

// Detect checks XYLEM_LANG, LC_ALL, LC_MESSAGES, LANG in order, defaulting to zh.
func Detect() string {
	for _, key := range []string{"XYLEM_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := normalize(os.Getenv(key)); l != "" {
			return l
		}
	}
	return Zh
}

// T returns the text for key; falls back to English, then to the key itself.
func T(key string) string {
	if s := lookup(Lang(), key); s != "" {
		return s
	}
	if s := lookup(En, key); s != "" {
		return s
	}
	if s := lookup(Zh, key); s != "" {
		return s
	}
	return key
}

// Tf is the formatted variant of T (formats arguments that need no translation).
func Tf(key string, args ...any) string {
	if len(args) == 0 {
		return T(key)
	}
	return fmt.Sprintf(T(key), args...)
}

func lookup(lang, key string) string {
	if m, ok := catalog[lang]; ok {
		return m[key]
	}
	return ""
}

func build(zh, en map[string]string) map[string]map[string]string {
	return map[string]map[string]string{Zh: zh, En: en}
}

var catalog = build(zhMessages, enMessages)

var zhMessages = map[string]string{
	// common
	"common.configured":    "已配置",
	"common.hidden":        "（已隐藏）",
	"common.not_set":       "未配置",
	"common.installed":     "已安装",
	"common.not_installed": "未安装",
	"common.manual":        "手动输入",

	// setup
	"setup.err":              "错误: %v",
	"setup.models_failed":    "读取网关模型失败: %v",
	"setup.models_hint":      "提示: 网关是否已启动？key 是否正确（--key 或 XYLEM_API_KEY）？",
	"setup.model_warn":       "警告: 模型 %q 不在网关可用模型里（仍会写入，网关会按智能选型处理）",
	"setup.window_catalog":   "    窗口: %d / 输出 %d（来自网关目录中该模型的值）\n",
	"setup.window_table":     "    窗口: %d / 输出 %d（来自本地模型表，models.dev 同步）\n",
	"setup.window_auto":      "    窗口: %d（auto 取可用模型里最小的窗口，任何选型都不会超）",
	"setup.window_unknown":   "    未找到该模型的窗口信息：不写窗口参数，交给网关按请求决定",
	"setup.table_warn":       "模型表同步失败（联网后 `xylem models sync` 可修复）: %v",
	"setup.unknown_agent":    "未知 agent: %s（支持 claude / codex）",
	"setup.apply_failed":     "[%s] 生成配置失败: %v",
	"setup.header":           "==> %s\n    配置文件: %s\n",
	"setup.preview_start":    "--- 预览开始 ---",
	"setup.preview_end":      "--- 预览结束 ---",
	"setup.preview_redacted": "（预览中 %d 处凭据值已用 *** 隐藏；实际写入保留原值）",
	"setup.confirm_write":    "    写入 %s？[y/N]: ",
	"setup.skipped":          "    已跳过",
	"setup.write_failed":     "    写入失败: %v",
	"setup.written":          "    已写入。凭据来源: %s\n    验证: %s\n",
	"setup.key_no_auth":      "未配置（网关未开启鉴权）",
	"setup.flag_model":       "auto 或具体模型名",
	"setup.flag_gateway":     "网关地址",
	"setup.flag_token":       "设备 token（--key 为兼容别名）",
	"setup.flag_dry":         "只预览",
	"setup.flag_yes":         "跳过确认",
	"setup.flag_compress":    "压缩链路：off（默认）或 auto（探测到的 billion-context 在运行时，把 Agent 指向它）",
	"setup.compress_via":     "压缩链路：%s · %s → Agent 的 base URL 为 %s",
	"setup.compress_absent":  "压缩链路：未探测到 billion-context，按直连写入",
	"setup.compress_bad":     "未知的 --compress 取值 %q（可用：off / auto）",

	// models
	"models.usage":       "用法: xylem models [list] | xylem models sync [--from URL|路径]（默认从 models.dev 拉取）",
	"models.header":      "模型表（%d 项）\n  模型                      显示名                              窗口     输出  图像\n",
	"models.empty":       "模型表为空",
	"models.local":       "本地表: %s\n",
	"models.meta":        "来源: %s · 同步于 %s · 本地表: %s\n",
	"models.sync_auto":   "正在从 models.dev 同步模型表…\n",
	"models.sync_ok":     "已同步 %d 项 → %s\n",
	"models.sync_source": "来源: %s\n",
	"models.sync_failed": "同步失败: %v\n",
	"models.unknown_arg": "未知参数: %s\n",
	"models.image_yes":   "支持",
	"models.image_no":    "不支持",
	"cmd.models.short":   "查看或同步模型表（窗口 / 输出 / 图像，来自 models.dev）",

	// status
	"status.gateway":       "网关: %s",
	"status.unavailable":   "  状态: 不可用（%v）",
	"status.key_from":      "  平台 key: 来自 %s",
	"status.key_none":      "  平台 key: 未配置",
	"status.models_failed": "  模型: 读取失败（%v）",
	"status.models_count":  "  可用模型: %d",
	"status.model_row":     "    · %-34s quality %.2f cost %.4f ctx %d",
	"status.config":        "  config: %s",
	"status.model":         "  model : %s",
	"status.base":          "  base  : %s",

	// agents
	"agents.mark_installed":      "✓ %s",
	"agents.mark_installed_bare": "✓ 已安装",
	"agents.mark_missing":        "✗ 未安装",
	"agents.window_removed":      "%s: %s → 移除（未选具体模型，窗口交给网关）",
	"agents.row":                 "%-6s %-12s %-22s %s",
	"agents.config":              "       config: %s",
	"agents.claude.desc":         "Anthropic 协议 · /v1/messages",
	"agents.codex.desc":          "OpenAI Responses 协议 · /v1/responses",
	"agents.opencode.desc":       "OpenAI 兼容 · opencode.json 自定义 provider",
	"agents.hermes.desc":         "OpenAI 兼容 · ~/.hermes/config.yaml 自定义 provider",
	"agents.hermes_env":          ".env 写入 XYLEM_GATEWAY_KEY（%s）",
	"agents.omp.desc":            "OpenAI 兼容 · models.yml 自定义 provider",

	// codex stale process hints
	"codex.stale_appserver":     "⚠ app-server 可能持有旧配置（早于 config.toml 修改）；如 TUI 报 provider 未配置，执行: pkill -f 'codex app-server'",
	"codex.stopped_appserver":   "已停掉旧 codex app-server (pid %d) 以便加载新配置",
	"codex.section_updated":     "[model_providers.xylem] 已更新",
	"codex.section_added":       "[model_providers.xylem] 已新增",
	"codex.env_removed":         "env.ANTHROPIC_API_KEY: 删除空值",
	"opencode.legacy_removed":   "provider.xylem: 旧版配置已移除",
	"opencode.comments_dropped": "原文件的注释会在写入时移除（已备份 .bak）",

	// TUI
	"tui.connecting":           "连接中…",
	"tui.unavailable":          "不可用",
	"tui.online":               "● 在线",
	"tui.key":                  "平台 key: ",
	"tui.loading":              "正在读取网关状态与模型…",
	"tui.need_key":             "网关需要平台 key",
	"tui.key_hint":             "输入后回车确认 · Ctrl+C 退出",
	"tui.gateway_prompt":       "本地网关未启动，请输入远程网关地址",
	"tui.gateway_hint":         "输入或粘贴地址后回车 · Esc 退出 · 例: http://192.168.1.10:10178",
	"tui.using_gateway":        "正在使用网关 %s",
	"tui.gateway_invalid":      "网关地址无效（需要 http 或 https）：%q",
	"tui.gateway_not_saved":    "网关地址 %s 没能记住（配置目录不可写：%v），本次仍用它",
	"tui.step_agent":           "① 选择 Agent",
	"tui.step_model":           "② 选择模型",
	"tui.step_compress":        "③ 上下文压缩",
	"tui.step_confirm":         "④ 确认写入",
	"tui.current":              "  当前: ",
	"agents.mark_outdated":     "↑ 可更新 → %s",
	"agents.install_hint":      "未安装或可更新的条目：xylem agents --install <id>（加 --dry-run 只看命令）；TUI 内按 Enter 执行",
	"install.opencode_windows": "Windows 请安装 OpenCode 桌面版：https://opencode.ai/docs/#desktop",
	"install.unknown_agent":    "未知 agent：%s",
	"install.no_command":       "%s 没有可用的安装命令",
	"install.failed":           "%s 安装失败：%v",
	"install.done":             "%s 安装完成",

	"tui.nav_agent":        "↑/↓ 选择 · Enter 下一步 · q 退出",
	"tui.not_installed":    "未安装",
	"tui.press_install":    "Enter 安装",
	"tui.update_available": "↑ %s 可更新",
	"tui.update_hint":      "Enter 更新",
	"tui.installing":       "正在安装 %s …",
	"tui.installing_hint":  "安装脚本在本终端运行，完成后自动继续",
	"tui.install_failed":   "安装失败：%v",

	"tui.nav_model":                 "↑/↓ 选择 · Enter 下一步 · Esc 返回",
	"tui.compress_probing":          "正在探测 billion-context …",
	"tui.compress_reuse":            "已复用 8787 上的共享实例 %s（版本 %s）",
	"tui.compress_own":              "已自建 18790 上的 xylem 实例 %s（版本 %s）",
	"tui.compress_absent":           "未部署 billion-context：本次写入将直连网关",
	"tui.compress_via":              "Agent 将经 %s 压缩后转发",
	"tui.compress_deploy_hint":      "d 部署专属实例（18790，与 8787 互不影响）· Enter 跳过并直连",
	"tui.compress_skip":             "Enter 继续 · Esc 继续（直连）",
	"tui.compress_window_declared":  "window: 已声明 %d",
	"tui.compress_window_unchanged": "window: 未变化",
	"tui.compress_window_warn":      "window: 刷新失败（不影响继续）：%v",
	"tui.confirm_via_compress":      "经压缩链路 %s",
	"tui.confirm_direct":            "直连（未启用压缩）",
	"tui.auto_label":                "auto · 智能选型（质量/成本/延迟）",
	"tui.confirm_auto":              "auto（网关智能选型，别名 xylem-auto-1.1）",
	"tui.confirm_ctx":               "%d tokens · 输出 %d（所选模型的真实值）",
	"tui.confirm_warn":              "将修改上述文件（自动备份 .bak-时间戳）",
	"tui.confirm_hint":              "Enter 写入 · Esc 返回",
	"tui.writing":                   "正在写入配置…",
	"tui.done":                      "✓ 已写入",
	"tui.file":                      "文件: ",
	"tui.field_model":               "模型  : ",
	"tui.field_gateway":             "网关  : ",
	"tui.field_compress":            "压缩  : ",
	"tui.field_file":                "文件  : ",
	"tui.field_context":             "上下文: ",
	"tui.verify":                    "验证: ",
	"tui.enter_exit":                "Enter 退出",
	"tui.failed":                    "✗ 操作失败",
	"tui.failed_hint":               "Enter 退出 · 也可用 xylem status 排查",

	// gateway logs
	"log.migrated":      "已将旧配置转换为 %s（旧文件保留，可自行删除）",
	"log.reloaded":      "已重新读取配置和模型表",
	"log.reload_failed": "重新读取配置失败，继续使用内存中的旧配置：%v",

	// lang subcommand
	"lang.usage":          "用法: xylem lang [zh|en]",
	"lang.current":        "当前语言: %s（来源: %s）",
	"lang.saved":          "已写入 %s: language = %s",
	"lang.failed":         "写入语言失败: %v",
	"lang.source_flag":    "--lang",
	"lang.source_env":     "XYLEM_LANG",
	"lang.source_config":  "config.language",
	"lang.source_system":  "系统语言",
	"lang.source_default": "默认",

	// update
	"update.up_to_date":                  "已是最新版本",
	"update.available":                   "有新版本 %s（当前 %s）",
	"update.run_upgrade":                 "运行 xylem update 或 xylem upgrade 更新",
	"update.prompt":                      "按 Enter 更新，输入其它内容则跳过：",
	"update.skipped":                     "已跳过更新",
	"update.check_failed":                "检查更新失败：%v",
	"update.upgrading":                   "正在更新到 %s…",
	"update.asset_missing":               "该版本没有本平台的包：%s",
	"update.download_failed":             "下载失败：%v",
	"update.checksum_failed":             "校验和不匹配：%v",
	"update.extract_failed":              "解包失败：%v",
	"update.install_failed":              "安装失败：%v",
	"update.done":                        "已更新到 %s（%s，旧二进制保留为 .bak-<时间戳>）",
	"update.manual_restart":              "二进制已更新。没有找到由 xylem gateway 或 xylem docker 记下的、仍在运行的网关，所以没有重启。下次请手动重启。",
	"update.manual_restart_current":      "没有更换二进制。没有找到由 xylem gateway 或 xylem docker 记下的、仍在运行的网关，所以没有重启。请手动重启。",
	"update.restarted_local":             "已用新二进制重启本机网关（%s）。",
	"update.restarted_local_current":     "已用当前二进制重启本机网关（%s）。",
	"update.restarted_container":         "已用新二进制重建容器 %s。",
	"update.restarted_container_current": "已用当前二进制重建容器 %s。",
	"update.restart_failed":              "二进制已更新，但重启网关失败：%v",
	"update.restart_failed_current":      "没有更换二进制，但重启网关失败：%v",
	"update.older_refused":               "拒绝安装 %s：它比当前版本 %s 旧。没有下载，也没有重启网关。",
	"update.bad_args":                    "未知参数：%s。用法：xylem update [gateway] [版本]，例如 gateway 或 v2.10.2",
	"gateway.port_busy":                  "端口 %d 已被占用。已退出，没有停止或删除任何容器。",
	"gateway.port_unknown":               "无法从地址 %s 解析端口",
	"gateway.state_failed":               "无法记下网关状态：%v",
	"gateway.started":                    "网关已在后台运行：%s",
	"gateway.pid":                        "pid: %d",
	"gateway.log":                        "日志: %s",
	"gateway.exited":                     "网关进程在开始监听前就退出了。日志：%s",
	"gateway.not_ready":                  "网关没有在端口 %d 上开始监听。刚才启动的进程已停下，其它进程和容器保持原样。日志：%s",
	"gateway.start_failed":               "没有启动网关：%v",
	"gateway.bad_pid":                    "没有启动网关：没有得到正在监听的进程。",
	"gateway.already_running":            "记下的本机网关已在运行。没有再启动一个。",
	"gateway.no_record":                  "没有找到 xylem gateway 记下的本机网关。没有停止或重载任何进程。",
	"gateway.not_local":                  "记下的网关是容器，不是本机进程。这次命令只管理本机网关。",
	"gateway.mismatch":                   "记下的本机网关对不上正在运行的进程。没有发送信号。",
	"gateway.stopped":                    "已停止本机网关（pid %d）。",
	"gateway.reloaded":                   "已通知本机网关重新读取配置（pid %d）。",
	"gateway.reload_unsupported":         "Windows 不能热重载配置。请改用 xylem gateway restart。",
	"docker.no_docker":                   "docker 模式需要 docker 命令。没有找到，已退出，没有启动容器。",
	"docker.daemon":                      "docker 守护进程没有响应。已退出，没有构建镜像，也没有改动容器。",
	"docker.name_exists":                 "已有名为 %s 的容器。已退出，没有删除或停止任何容器。",
	"docker.protected":                   "拒绝操作受保护的容器 %s",
	"docker.bad_port":                    "端口必须是 1 到 65535 的整数",
	"docker.bad_image":                   "镜像标签无效",
	"docker.bad_name":                    "容器名无效",
	"docker.bad_data":                    "数据目录无效",
	"docker.bad_user":                    "uid:gid 无效",
	"docker.list_failed":                 "无法列出容器。已退出，没有删除或停止任何容器。",
	"docker.build_failed":                "本地构建镜像失败。没有推送镜像，也没有删除已有容器。",
	"docker.run_failed":                  "docker run 失败。没有删除或停止任何容器。",
	"docker.windows_user":                "Windows 没有 POSIX uid/gid，本次不以 --user 运行，也不伪造 uid。Docker Desktop 绑定目录在资源管理器里通常仍属于当前用户；若 docker 指向远程 Linux 引擎，容器内新建的文件会属于 root。",
	"docker.starting":                    "启动容器 %s：宿主端口 %d -> 容器 10178，数据 %s -> /home/xylem/.xylem",
	"docker.ready":                       "网关已在容器中运行: http://127.0.0.1:%d",
	"docker.image_local":                 "镜像: %s（仅本机，未推送）",
	"docker.logs":                        "日志: docker logs -f %s",

	// superagent (xylem agent init)
	"cmd.agent.short":            "superagent：只持网关令牌的零密钥 agent",
	"cmd.agent.init.short":       "设备码登录网关，生成 ~/.xylem/tui/agent.yaml（不含任何厂商密钥）",
	"cmd.agent.init.long":        "申请设备码 → 浏览器确认 → 轮询取 token → 写 ~/.xylem/tui/agent.yaml（0600）。\nagent.yaml 只放网关地址与网关签发的设备 token；加载时若出现厂商密钥字段会直接报错。\n文件已存在时不覆盖，需显式加 --force。",
	"agent.init.flag_gateway":    "网关地址，默认 http://127.0.0.1:10178",
	"agent.init.flag_model":      "默认模型；留空则交给网关智能选型",
	"agent.init.flag_force":      "覆盖已存在的 agent.yaml",
	"agent.init.flag_timeout":    "等待授权的最长时间，如 5m（不超过设备码有效期）",
	"agent.init.flag_no_browser": "不自动打开浏览器",
	"agent.init.exists":          "%s 已存在，未做任何改动；确认要覆盖请加 --force",
	"agent.init.start_failed":    "申请设备码失败: %v",
	"agent.init.gateway_hint":    "请确认网关已启动，地址正确（--gateway 或 XYLEM_GATEWAY_URL）",
	"agent.init.approve":         "请在浏览器中确认这台设备：",
	"agent.init.user_code":       "  设备码: %s",
	"agent.init.waiting":         "等待授权…（最多 %s）",
	"agent.init.token_failed":    "获取 token 失败: %v",
	"agent.init.timeout":         "等待授权超时，未写入任何文件；请重新运行 xylem agent init",
	"agent.init.save_failed":     "写入失败: %v",
	"agent.init.verify_failed":   "写出的配置未通过自检: %v",
	"agent.init.model_auto":      "（未设置，交给网关智能选型）",
	"agent.init.written":         "✅ 已写入 %s（权限 0600）\n    gateway: %s\n    model  : %s\n    token  : 已写入（%d 字符，不回显）",
	"agent.vendor_key":           "拒绝加载 %s：字段 %s %s。agent 不应持有厂商密钥，只持 gateway token；请删除该字段后重新运行 xylem agent init。",
	"agent.vendor_field":         "是厂商密钥字段（%s）",
	"agent.vendor_value":         "的值形如厂商密钥（sk- 前缀）",
	"agent.parse_failed":         "解析 %s 失败: %v",
	"agent.incomplete":           "%s 缺少 gateway 或 token",

	// migrate-data
	"migrate.flag_apply":        "真正写入磁盘（默认只打印对照表）",
	"migrate.usage":             "用法: xylem migrate-data [--apply]",
	"migrate.roots":             "旧目录: %s\n客户端: %s\n服务端: %s",
	"migrate.table_header":      "%-24s %-46s %s\n",
	"migrate.col_action":        "动作",
	"migrate.col_file":          "文件",
	"migrate.col_target":        "目标",
	"migrate.no_target":         "-",
	"migrate.action.move":       "搬移",
	"migrate.action.exists":     "已存在（不覆盖）",
	"migrate.action.inplace":    "已就位",
	"migrate.action.leave":      "遗留（不搬）",
	"migrate.dry_summary":       "dry-run：可搬移 %d 个，同名不覆盖 %d 个，遗留不搬 %d 个。确认后加 --apply 执行。",
	"migrate.applied":           "已搬移 %d 个文件；同名未覆盖 %d 个，遗留未动 %d 个。",
	"migrate.conflict_hint":     "同名文件已在目标目录存在（客户端 %s / 服务端 %s），没有覆盖；确认后手动处理。",
	"migrate.leftover_hint":     "遗留文件不搬移，确认可删后自行删除。",
	"migrate.err_server_legacy": "服务端目录仍是旧目录 %s：先按部署清单设置 XYLEM_HOME（见 deploy/env/prod.env）再迁移。",
	"migrate.err_no_legacy":     "没有旧布局：%s 不存在。",
	"migrate.err":               "迁移失败: %v",
	"migrate.notice":            "数据在旧位置（%s）。运行 xylem migrate-data 查看对照，加 --apply 执行迁移。",

	// command help
	"cmd.short":                 "Xylem Gateway：AI 路由网关 + Agent 接入工具",
	"cmd.long":                  "Xylem Gateway 单二进制工具。\n\n  开发:  xylem serve [--addr :10178]（前台，不写状态）\n  网关:  xylem gateway [start|stop|reload|restart]（开发机自用：后台启动/停止/热重载/重启；无子命令时等同 start。正式部署用 make deploy）\n  容器:  xylem docker [--port 10178]（开发机自用：docker run -d，命令返回；正式部署用 make deploy）\n  更新:  xylem update [gateway] [vX.Y.Z]（同 upgrade。无参数时有更新才重启；写了 gateway 时，已是最新也重启仍在运行的网关。比当前旧的版本直接拒绝。读不到命令行时不杀进程。version --check 不重启）\n  接入:  xylem setup --agent claude|codex|opencode|omp [--model auto] [--dry-run] [--yes]\n  查看:  xylem status / xylem agents\n  交互:  xylem tui（选择 Agent 与模型；--gateway 指定一次会记住，地址框可以粘贴）\n  迁移:  xylem migrate-data [--apply]（旧 ~/.xylem 分拣到客户端/服务端两个根）\n  语言:  xylem lang [zh|en]",
	"cmd.serve.short":           "前台启动网关，不写状态（默认监听 :10178）",
	"cmd.serve.addr":            "监听地址，如 :10178 或 127.0.0.1:8080",
	"cmd.gateway.short":         "管理本机后台网关：启动、停止、重载、重启（开发机自用；正式部署用 make deploy）",
	"cmd.gateway.start.short":   "后台启动本机网关",
	"cmd.gateway.stop.short":    "停止记下的本机网关",
	"cmd.gateway.reload.short":  "让记下的本机网关重新读取配置，不换进程",
	"cmd.gateway.restart.short": "停止记下的本机网关，再按原地址启动",
	"cmd.docker.short":          "用本地镜像在 Docker 中启动网关（开发机自用；正式部署用 make deploy）",
	"cmd.docker.port":           "宿主端口，默认 10178；容器内仍监听 10178",
	"cmd.docker.image":          "本地镜像标签，默认 xylem-gateway:stable，不推送",
	"cmd.docker.data":           "数据目录，挂到容器内 /home/xylem/.xylem",
	"cmd.docker.name":           "容器名，默认 xylem-gateway",
	"cmd.docker.dry_run":        "只打印启动参数，不下载、不构建、不创建容器",
	"cmd.tui.short":             "交互式界面：选择 Agent 与模型并写入配置",
	"cmd.tui.flag_gateway":      "网关地址。指定一次会记住，下次可省略；再指定就修改。地址框可以粘贴",
	"cmd.tui.long":              "交互式选择 Agent 与模型并写入配置。\n\n--gateway 指定一次会记住，下次运行 xylem tui 可以省略；再指定就修改。从未指定、也没有记住的地址时，用 XYLEM_GATEWAY_URL，否则 http://127.0.0.1:10178。这两种默认不写入记录。\n地址框可以粘贴，按回车后才连接。",
	"cmd.setup.short":           "写入 Agent 配置（Claude Code / Codex CLI）",
	"cmd.status.short":          "查看网关状态、可用模型与各 Agent 当前配置",
	"cmd.agents.short":          "列出支持的 Agent 与安装检测结果",
	"cmd.version.short":         "打印版本号；--check 只检查，不升级也不重启",
	"cmd.upgrade.short":         "同 update。gateway 与版本号可换顺序",
	"cmd.update.short":          "升级二进制。gateway 在已是最新时仍重启仍在运行的网关，也可指定版本",
	"cmd.migrate.short":         "把旧 ~/.xylem 里的文件分拣到客户端目录与服务端目录（默认 dry-run）",
	"cmd.update.long": `与 upgrade 相同。gateway 和版本号可以任意顺序。

不带参数：有更新才下载并替换二进制，然后重启状态对得上、且仍在运行的网关。已是最新就停止，不重启。

gateway：先把二进制升到最新（已是最新就不再下载），再重启状态文件里那个仍在运行的网关，让它用上当前二进制。本机网关走后台启动；容器网关重建本地镜像，只替换带 xylem.gateway=1 标签的那个容器。

版本号只接受 2.10.2 或 v2.10.2 这种三段版本。比当前新才下载替换。比当前旧就拒绝，不下载，不重启。指定了 gateway 且目标就是当前版本时，不下载，仍重启已记录且仍在运行的网关。

没有状态、对不上，或网关没在跑：只处理二进制，并说明要手动重启。不会把网关拉起来，也不会停止或删除别的容器。
这些名字会被拒绝：xylem-gateway-gateway-1、xylem-kq-db。
Windows 上读不到进程命令行时，不按 pid 结束进程，只升级二进制并说明要手动重启。
xylem version --check 只检查，不升级，也不重启。`,
	"cmd.lang.short": "查看或设置界面语言（zh / en）",
	"cmd.lang.use":   "zh 或 en；省略则显示当前设置",
	"cmd.flag_lang":  "输出语言：zh 或 en（默认跟随系统）",

	// bili (billion-context) compression chain, read-only status
	"cmd.bili.short":             "查看或部署上下文压缩（billion-context）",
	"cmd.bili.long":              "status 只做只读探测：分别报 127.0.0.1:8787 上的共享实例与 xylem 自管的 127.0.0.1:18790 是否在跑（各自 absent / up 版本），再用一行 routing 说明实际走哪个（reuse 优先），自建配置存在时还会报窗口声明。deploy 在 8787 已在运行时直接复用、不写任何文件；否则用独立配置 ~/.config/billion-context/xylem.json 在 18790 起一个 xylem-bili 服务，并声明所选模型的上下文窗口（--window N 可直接指定，解不出时会警告而不是静默跳过）。自建实例使用独立会话库 sessions-xylem，不与 8787 共享。stop 只停 xylem-bili，绝不触碰 8787 上的共享实例。",
	"bili.status.mode":           "mode: %s",
	"bili.status.origin":         "origin: %s",
	"bili.status.version":        "version: %s",
	"bili.status.unknown":        "（未知）",
	"bili.status.hint":           "hint: %s",
	"bili.status.shared":         "shared: %s（127.0.0.1:8787）",
	"bili.status.own":            "own: %s（127.0.0.1:18790）",
	"bili.status.absent":         "absent",
	"bili.status.up":             "up %s",
	"bili.status.routing":        "routing: %s",
	"bili.status.routing_reuse":  "复用共享实例 %s（reuse 优先）",
	"bili.status.routing_own":    "自建实例 %s",
	"bili.status.routing_direct": "直连网关，不经压缩",
	"bili.status.window":         "window: providers[%s].models[%s].context = %d",
	"bili.status.window_missing": "window: 未声明（providers[%s].models[%s] 缺 context，重新执行 xylem bili deploy --own，或加 --window N）",
	"bili.unknown_action":        "未知的 bili 动作 %q（可用：status / deploy / stop）",

	// bili deploy / stop
	"bili.deploy.flag_dry":            "只打印将要写入的文件与将要执行的命令，不落盘、不执行",
	"bili.deploy.flag_own":            "即使 8787 上的共享实例在运行，也部署 xylem 专属的 18790 实例",
	"bili.deploy.reuse":               "复用已在运行的共享实例 %s，不写文件、不启停任何服务",
	"bili.deploy.running":             "xylem 自管实例已在运行（%s，版本 %s），无需重复部署",
	"bili.deploy.dryrun":              "dry-run：以下内容不会写入，命令不会执行",
	"bili.deploy.summary":             "配置 %s · 端口 %d · 服务 %s",
	"bili.deploy.config_written":      "已写入独立配置 %s",
	"bili.deploy.config_kept":         "保留已有配置 %s（未改动）",
	"bili.deploy.starting":            "正在注册并启动 xylem-bili …",
	"bili.deploy.unit_dryrun":         "将写入单元文件 %s：",
	"bili.deploy.flag_gateway":        "Agent 要连的网关地址，其 origin 会成为 bili 配置里 providers 的键",
	"bili.deploy.flag_window":         "显式指定声明的上下文窗口（tokens），跳过 /v1/models 与本地模型表",
	"bili.deploy.window_unresolved":   "这些可路由模型没有已知窗口：%s；声明的 %d 是可能偏高的下界（已知最小值与模型表 auto 行取得），如需精确请用 --window N",
	"bili.deploy.window_dryrun":       "还会在 bili 配置里声明 providers[%s].models[%s].context（dry-run 不写入）",
	"bili.deploy.window_skipped":      "未能读取网关模型列表，跳过窗口声明（部署仍会继续）：%v",
	"bili.deploy.window_unknown":      "网关与本地模型表都没有已知窗口，未声明 providers[%s] 的 context；bili 会退回自己的兜底窗口，压缩触发点可能错位。手动指定：xylem bili deploy --own --window N",
	"bili.deploy.window_override":     "已用 --window 指定窗口，跳过 /v1/models 探测",
	"bili.deploy.sessions_added":      "已有配置 %s 补上了独立会话库 sessions.dir = %s（其余键未改动）",
	"bili.deploy.window_failed":       "写入窗口声明失败：%v",
	"bili.deploy.window_declared":     "已声明 providers[%s].models[%s].context = %d（来源 %s）",
	"bili.deploy.window_kept":         "providers[%s].models[%s].context 已是 %d，未改动",
	"bili.deploy.window_timeout":      "窗口声明刷新超时（不影响继续）",
	"bili.deploy.unit_written":        "已写入单元文件 %s",
	"bili.deploy.systemctl_failed":    "systemctl --user 执行失败：%v",
	"bili.deploy.launchctl_failed":    "launchctl 执行失败：%v",
	"bili.deploy.not_ready":           "%s 在 5 秒内没有响应；查看服务日志后重试",
	"bili.deploy.ready":               "xylem-bili 已就绪：%s（版本 %s）",
	"bili.deploy.windows_unsupported": "Windows 不支持自动部署 xylem-bili；请按上面的命令手动启动",
	"bili.deploy.windows_manual":      "手动启动：先确保 %s 存在（端口 %d），然后执行：",
	"bili.stop.dryrun":                "dry-run：以下命令不会执行",
	"bili.stop.done":                  "已停止并禁用 xylem-bili",
	"bili.stop.purged":                "已删除单元文件与独立配置 %s",
	"bili.stop.systemctl_failed":      "systemctl --user 执行失败：%v",
	"bili.stop.flag_purge":            "同时删除单元文件与独立配置（不含 8787 上的共享实例）",
	"bili.stop.windows_manual":        "Windows 上请手动结束 bili 进程；xylem 不会自动停止任何服务",

	// gateway client / verify commands
	"gw.connect_failed":     "无法连接网关 %s：%v",
	"gw.health_failed":      "网关健康检查失败 %d：%s",
	"gw.models_failed":      "读取模型失败 %d：%s",
	"verify.claude":         `claude -p "只回复两个字：收到"`,
	"verify.hermes":         `hermes chat -q "只回复两个字：收到"`,
	"verify.hermes_restart": "正在跑的 hermes-gateway 仍是旧配置，需要自己执行 hermes gateway restart 后，session_affinity_header 才会生效。",
	"verify.codex":          `codex exec "只回复两个字：收到"`,
	"verify.opencode":       `opencode run "只回复两个字：收到"`,
	"verify.omp":            `omp -p "只回复两个字：收到"`,

	// fallback (failure-aware rerouting)
	"fallback.reason.rate_limited":    "限流（429）",
	"fallback.reason.quota_exceeded":  "额度耗尽",
	"fallback.reason.capacity":        "容量打满（503/529）",
	"fallback.reason.upstream_5xx":    "上游 5xx",
	"fallback.reason.network":         "网络错误 / 超时",
	"fallback.reason.client_error":    "请求自身错误（不改道）",
	"fallback.reason.budget_exceeded": "预估额度已超（仅影响排序）",
	"fallback.note":                   "统计来自网关自己的请求账本。额度是按账本里的 token 数估算的，不查询厂商真实余额——各家都没有这个接口，数字只能当参考。",
}

var enMessages = map[string]string{
	"common.configured":    "configured",
	"common.hidden":        "(hidden)",
	"common.not_set":       "not set",
	"common.installed":     "installed",
	"common.not_installed": "not installed",
	"common.manual":        "entered manually",

	"setup.err":              "error: %v",
	"setup.models_failed":    "failed to read gateway models: %v",
	"setup.models_hint":      "hint: is the gateway running? is the key correct (--key or XYLEM_API_KEY)?",
	"setup.model_warn":       "warning: model %q is not in the gateway model list (writing anyway; the gateway falls back to auto)",
	"setup.window_catalog":   "    window: %d / output %d (from the gateway catalog for this model)\n",
	"setup.window_table":     "    window: %d / output %d (from the local table synced from models.dev)\n",
	"setup.window_auto":      "    window: %d (auto uses the smallest window among available models, so no routing can overflow)",
	"setup.window_unknown":   "    no window known for this model: leaving it unset so the gateway decides per request",
	"setup.table_warn":       "model table sync failed (run `xylem models sync` once online): %v",
	"setup.unknown_agent":    "unknown agent: %s (supported: claude / codex)",
	"setup.apply_failed":     "[%s] failed to build config: %v",
	"setup.header":           "==> %s\n    config file: %s\n",
	"setup.preview_start":    "--- preview start ---",
	"setup.preview_end":      "--- preview end ---",
	"setup.preview_redacted": "(%d credential values masked as *** in this preview; the real write keeps the originals)",
	"setup.confirm_write":    "    write %s? [y/N]: ",
	"setup.skipped":          "    skipped",
	"setup.write_failed":     "    write failed: %v",
	"setup.written":          "    written. credential source: %s\n    verify: %s\n",
	"setup.key_no_auth":      "not set (gateway auth disabled)",
	"setup.flag_model":       "auto or a concrete model name",
	"setup.flag_gateway":     "gateway URL",
	"setup.flag_token":       "device token (--key is a deprecated alias)",
	"setup.flag_dry":         "preview only",
	"setup.flag_yes":         "skip confirmation",
	"setup.flag_compress":    "compression chain: off (default) or auto (point the agent at a running billion-context)",
	"setup.compress_via":     "compression: %s · %s → agent base URL is %s",
	"setup.compress_absent":  "compression: no billion-context detected, writing the direct gateway",
	"setup.compress_bad":     "unknown --compress value %q (use: off / auto)",

	// models
	"models.usage":       "usage: xylem models [list] | xylem models sync [--from URL|path]  (models.dev by default)",
	"models.header":      "model table (%d)\n  model                     display                           window   output  image\n",
	"models.empty":       "the model table is empty",
	"models.local":       "local table: %s\n",
	"models.meta":        "source: %s · synced %s · local table: %s\n",
	"models.sync_auto":   "syncing the model table from models.dev...\n",
	"models.sync_ok":     "synced %d entries -> %s\n",
	"models.sync_source": "source: %s\n",
	"models.sync_failed": "sync failed: %v\n",
	"models.unknown_arg": "unknown argument: %s\n",
	"models.image_yes":   "yes",
	"models.image_no":    "no",
	"cmd.models.short":   "show or sync the model table (window / output / image, from models.dev)",

	"status.gateway":       "gateway: %s",
	"status.unavailable":   "  status: unavailable (%v)",
	"status.key_from":      "  platform key: from %s",
	"status.key_none":      "  platform key: not set",
	"status.models_failed": "  models: read failed (%v)",
	"status.models_count":  "  models available: %d",
	"status.model_row":     "    · %-34s quality %.2f cost %.4f ctx %d",
	"status.config":        "  config: %s",
	"status.model":         "  model : %s",
	"status.base":          "  base  : %s",

	"agents.mark_installed":      "✓ %s",
	"agents.mark_installed_bare": "✓ installed",
	"agents.mark_missing":        "✗ not installed",
	"agents.window_removed":      "%s: %s -> removed (no concrete model picked; the gateway owns the window)",
	"agents.row":                 "%-6s %-12s %-22s %s",
	"agents.config":              "       config: %s",
	"agents.claude.desc":         "Anthropic protocol · /v1/messages",
	"agents.codex.desc":          "OpenAI Responses protocol · /v1/responses",
	"agents.opencode.desc":       "OpenAI-compatible · custom provider in opencode.json",
	"agents.omp.desc":            "OpenAI-compatible · custom provider in models.yml",
	"agents.hermes.desc":         "OpenAI-compatible · custom provider in ~/.hermes/config.yaml",
	"agents.hermes_env":          "written to .env as XYLEM_GATEWAY_KEY (%s)",

	"codex.stale_appserver":     "⚠ app-server may hold stale config (older than config.toml); if the TUI reports the provider is not configured, run: pkill -f 'codex app-server'",
	"codex.stopped_appserver":   "stopped stale codex app-server (pid %d) so it reloads the new config",
	"codex.section_updated":     "[model_providers.xylem] updated",
	"codex.section_added":       "[model_providers.xylem] added",
	"codex.env_removed":         "env.ANTHROPIC_API_KEY: removed empty value",
	"opencode.legacy_removed":   "provider.xylem: removed the legacy block",
	"opencode.comments_dropped": "comments in the original file are dropped on write (a .bak backup is kept)",

	"tui.connecting":           "connecting…",
	"tui.unavailable":          "unavailable",
	"tui.online":               "● online",
	"tui.key":                  "platform key: ",
	"tui.loading":              "loading gateway status and models…",
	"tui.need_key":             "the gateway requires a platform key",
	"tui.key_hint":             "type then Enter · Ctrl+C to quit",
	"tui.gateway_prompt":       "local gateway not reachable — enter a remote gateway address",
	"tui.gateway_hint":         "type or paste an address, then Enter · Esc to quit · e.g. http://192.168.1.10:10178",
	"tui.using_gateway":        "using gateway %s",
	"tui.gateway_invalid":      "invalid gateway address (http or https required): %q",
	"tui.gateway_not_saved":    "gateway address %s was not remembered (config dir not writable: %v); using it for this run",
	"tui.step_agent":           "① choose an agent",
	"tui.step_model":           "② choose a model",
	"tui.step_compress":        "③ context compression",
	"tui.step_confirm":         "④ confirm write",
	"tui.current":              "  current: ",
	"agents.mark_outdated":     "↑ update → %s",
	"agents.install_hint":      "for missing/outdated entries: xylem agents --install <id> (add --dry-run to print the command); press Enter in the TUI",
	"install.opencode_windows": "install the OpenCode desktop app on Windows: https://opencode.ai/docs/#desktop",
	"install.unknown_agent":    "unknown agent: %s",
	"install.no_command":       "%s has no install command for this platform",
	"install.failed":           "%s install failed: %v",
	"install.done":             "%s installed",

	"tui.nav_agent":        "↑/↓ select · Enter next · q quit",
	"tui.not_installed":    "not installed",
	"tui.press_install":    "Enter to install",
	"tui.update_available": "↑ %s available",
	"tui.update_hint":      "Enter to update",
	"tui.installing":       "installing %s …",
	"tui.installing_hint":  "the installer runs in this terminal and continues automatically",
	"tui.install_failed":   "install failed: %v",

	"tui.nav_model":                 "↑/↓ select · Enter next · Esc back",
	"tui.compress_probing":          "probing billion-context …",
	"tui.compress_reuse":            "reusing the shared instance at %s (version %s)",
	"tui.compress_own":              "using the xylem-owned instance at %s (version %s)",
	"tui.compress_absent":           "billion-context is not deployed: this write goes straight to the gateway",
	"tui.compress_via":              "agents will be routed through %s",
	"tui.compress_deploy_hint":      "d deploy a dedicated instance (18790, independent of 8787) · Enter skip and go direct",
	"tui.compress_skip":             "Enter continue · Esc continue (direct)",
	"tui.compress_window_declared":  "window: declared %d",
	"tui.compress_window_unchanged": "window: unchanged",
	"tui.compress_window_warn":      "window: refresh failed (continue anyway): %v",
	"tui.field_compress":            "compress: ",
	"tui.confirm_via_compress":      "via compression %s",
	"tui.confirm_direct":            "direct (compression off)",
	"tui.auto_label":                "auto · smart selection (quality/cost/latency)",
	"tui.confirm_auto":              "auto (gateway smart selection, alias xylem-auto-1.1)",
	"tui.confirm_ctx":               "%d tokens · output %d (real values for the selected model)",
	"tui.confirm_warn":              "the files above will be modified (auto backup .bak-<timestamp>)",
	"tui.confirm_hint":              "Enter write · Esc back",
	"tui.writing":                   "writing config…",
	"tui.done":                      "✓ written",
	"tui.file":                      "file: ",
	"tui.field_model":               "model   : ",
	"tui.field_gateway":             "gateway : ",
	"tui.field_file":                "file    : ",
	"tui.field_context":             "context : ",
	"tui.verify":                    "verify: ",
	"tui.enter_exit":                "Enter to exit",
	"tui.failed":                    "✗ operation failed",
	"tui.failed_hint":               "Enter to exit · or run xylem status to diagnose",

	"log.migrated":      "converted the old config into %s (old file kept, you may delete it)",
	"log.reloaded":      "re-read config and the model table",
	"log.reload_failed": "re-reading config failed; keeping the previous in-memory catalog: %v",

	"lang.usage":          "usage: xylem lang [zh|en]",
	"lang.current":        "current language: %s (source: %s)",
	"lang.saved":          "saved %s: language = %s",
	"lang.failed":         "failed to save language: %v",
	"lang.source_flag":    "--lang",
	"lang.source_env":     "XYLEM_LANG",
	"lang.source_config":  "config.language",
	"lang.source_system":  "system locale",
	"lang.source_default": "default",

	"update.up_to_date":                  "already up to date",
	"update.available":                   "new version %s available (current %s)",
	"update.run_upgrade":                 "run xylem update or xylem upgrade to update",
	"update.prompt":                      "press Enter to update, anything else to skip: ",
	"update.skipped":                     "update skipped",
	"update.check_failed":                "update check failed: %v",
	"update.upgrading":                   "updating to %s…",
	"update.asset_missing":               "no package for this platform in that release: %s",
	"update.download_failed":             "download failed: %v",
	"update.checksum_failed":             "checksum verification failed: %v",
	"update.extract_failed":              "extract failed: %v",
	"update.install_failed":              "install failed: %v",
	"update.done":                        "updated to %s (%s, previous binary kept as .bak-<timestamp>)",
	"update.manual_restart":              "Binary updated. No running gateway recorded by xylem gateway or xylem docker could be confirmed, so it was left alone. Restart it manually.",
	"update.manual_restart_current":      "The binary was not replaced. No running gateway recorded by xylem gateway or xylem docker could be confirmed, so it was left alone. Restart it manually.",
	"update.restarted_local":             "Restarted the local gateway with the new binary (%s).",
	"update.restarted_local_current":     "Restarted the local gateway with the current binary (%s).",
	"update.restarted_container":         "Rebuilt container %s with the new binary.",
	"update.restarted_container_current": "Rebuilt container %s with the current binary.",
	"update.restart_failed":              "Binary updated, but restarting the gateway failed: %v",
	"update.restart_failed_current":      "The binary was not replaced, but restarting the gateway failed: %v",
	"update.older_refused":               "Refusing %s: it is older than the current version %s. Nothing was downloaded and the gateway was not restarted.",
	"update.bad_args":                    "unknown argument: %s. usage: xylem update [gateway] [version], for example gateway or v2.10.2",
	"gateway.port_busy":                  "Port %d is already in use. Exited without stopping or removing any container.",
	"gateway.port_unknown":               "Cannot parse a port from address %s",
	"gateway.state_failed":               "Could not record the gateway state: %v",
	"gateway.started":                    "Gateway is running in the background: %s",
	"gateway.pid":                        "pid: %d",
	"gateway.log":                        "Log: %s",
	"gateway.exited":                     "The gateway process exited before it listened. Log: %s",
	"gateway.not_ready":                  "The gateway did not start listening on port %d. The process just started was stopped. Every other process and container was left as it was. Log: %s",
	"gateway.start_failed":               "Could not start the gateway: %v",
	"gateway.bad_pid":                    "Could not start the gateway: no listening process was started.",
	"gateway.already_running":            "The recorded local gateway is already running. No second process was started.",
	"gateway.no_record":                  "No local gateway recorded by xylem gateway. No process was stopped or reloaded.",
	"gateway.not_local":                  "The recorded gateway is a container, not a local process. This command only manages the local gateway.",
	"gateway.mismatch":                   "The recorded local gateway does not match a running process. No signal was sent.",
	"gateway.stopped":                    "Stopped the local gateway (pid %d).",
	"gateway.reloaded":                   "Asked the local gateway to re-read its config (pid %d).",
	"gateway.reload_unsupported":         "Windows cannot reload config in place. Use xylem gateway restart.",
	"docker.no_docker":                   "Docker mode needs the docker command. It was not found, so no container was started.",
	"docker.daemon":                      "The Docker daemon did not respond. Exited without building an image or changing containers.",
	"docker.name_exists":                 "A container named %s already exists. Exited without deleting or stopping any container.",
	"docker.protected":                   "Refusing to touch protected container %s",
	"docker.bad_port":                    "Port must be an integer from 1 to 65535",
	"docker.bad_image":                   "Image tag is invalid",
	"docker.bad_name":                    "Container name is invalid",
	"docker.bad_data":                    "Data directory is invalid",
	"docker.bad_user":                    "uid:gid is invalid",
	"docker.list_failed":                 "Could not list containers. Exited without deleting or stopping any container.",
	"docker.build_failed":                "Local image build failed. Nothing was pushed and no existing container was removed.",
	"docker.run_failed":                  "docker run failed. No container was deleted or stopped.",
	"docker.windows_user":                "Windows has no POSIX uid/gid, so this run does not pass --user and does not invent one. Docker Desktop bind mounts are usually owned by the current user; if docker points at a remote Linux engine, files created in the container belong to root.",
	"docker.starting":                    "Starting container %s: host port %d -> container 10178, data %s -> /home/xylem/.xylem",
	"docker.ready":                       "Gateway is running in a container: http://127.0.0.1:%d",
	"docker.image_local":                 "Image: %s (local only, not pushed)",
	"docker.logs":                        "Logs: docker logs -f %s",

	// superagent (xylem agent init)
	"cmd.agent.short":            "superagent: a zero-key agent that holds only a gateway token",
	"cmd.agent.init.short":       "device-code login, then write ~/.xylem/tui/agent.yaml (no vendor keys)",
	"cmd.agent.init.long":        "request a device code → approve in the browser → poll for the token → write ~/.xylem/tui/agent.yaml (0600).\nagent.yaml holds only the gateway address and the gateway-issued device token; loading a file that carries a vendor key field is an error.\nAn existing file is never overwritten without --force.",
	"agent.init.flag_gateway":    "gateway base URL, default http://127.0.0.1:10178",
	"agent.init.flag_model":      "default model; empty leaves the choice to the gateway",
	"agent.init.flag_force":      "overwrite an existing agent.yaml",
	"agent.init.flag_timeout":    "how long to wait for the approval, e.g. 5m (never beyond the device code lifetime)",
	"agent.init.flag_no_browser": "do not open a browser",
	"agent.init.exists":          "%s already exists and was left untouched; pass --force to overwrite",
	"agent.init.start_failed":    "failed to request a device code: %v",
	"agent.init.gateway_hint":    "check that the gateway is running and the address is right (--gateway or XYLEM_GATEWAY_URL)",
	"agent.init.approve":         "approve this device in the browser:",
	"agent.init.user_code":       "  device code: %s",
	"agent.init.waiting":         "waiting for the approval… (at most %s)",
	"agent.init.token_failed":    "failed to obtain the token: %v",
	"agent.init.timeout":         "timed out waiting for the approval; nothing was written — rerun xylem agent init",
	"agent.init.save_failed":     "write failed: %v",
	"agent.init.verify_failed":   "the written config failed its own read-back check: %v",
	"agent.init.model_auto":      "(unset — the gateway picks per request)",
	"agent.init.written":         "✅ wrote %s (mode 0600)\n    gateway: %s\n    model  : %s\n    token  : written (%d chars, not echoed)",
	"agent.vendor_key":           "refusing to load %s: field %s %s. An agent must not hold vendor credentials — it holds only a gateway token; remove the field and rerun xylem agent init.",
	"agent.vendor_field":         "is a vendor credential field (%s)",
	"agent.vendor_value":         "holds a value shaped like a vendor key (sk- prefix)",
	"agent.parse_failed":         "failed to parse %s: %v",
	"agent.incomplete":           "%s is missing gateway or token",

	// migrate-data
	"migrate.flag_apply":        "actually write to disk (the default prints the before/after table only)",
	"migrate.usage":             "usage: xylem migrate-data [--apply]",
	"migrate.roots":             "legacy: %s\nclient: %s\nserver: %s",
	"migrate.table_header":      "%-24s %-46s %s\n",
	"migrate.col_action":        "ACTION",
	"migrate.col_file":          "FILE",
	"migrate.col_target":        "TARGET",
	"migrate.no_target":         "-",
	"migrate.action.move":       "move",
	"migrate.action.exists":     "keep (exists)",
	"migrate.action.inplace":    "in place",
	"migrate.action.leave":      "leftover",
	"migrate.dry_summary":       "dry run: %d to move, %d kept because the target exists, %d leftovers not moved. Re-run with --apply to do it.",
	"migrate.applied":           "moved %d file(s); %d kept because the target exists, %d leftovers untouched.",
	"migrate.conflict_hint":     "The target already exists (client %s / server %s), so nothing was overwritten; resolve those by hand.",
	"migrate.leftover_hint":     "Leftover files are not moved; delete them yourself once you have checked them.",
	"migrate.err_server_legacy": "The server root is still the legacy directory %s: set XYLEM_HOME from the deployment manifest (deploy/env/prod.env) before migrating.",
	"migrate.err_no_legacy":     "No legacy layout: %s does not exist.",
	"migrate.err":               "migration failed: %v",
	"migrate.notice":            "Data is still in the old location (%s). Run xylem migrate-data to see the plan, then --apply to move it.",

	"cmd.short":                 "Xylem Gateway: AI routing gateway + agent onboarding",
	"cmd.long":                  "Xylem Gateway single binary.\n\n  dev:      xylem serve [--addr :10178] (foreground, writes no state)\n  gateway:  xylem gateway [start|stop|reload|restart] (dev machines only: background start/stop/reload/restart; no subcommand means start. Production deploys with make deploy)\n  docker:   xylem docker [--port 10178] (dev machines only: docker run -d; production deploys with make deploy)\n  update:   xylem update [gateway] [vX.Y.Z] (same as upgrade. With no arguments a gateway restarts only after an upgrade; with gateway, a still-running recorded gateway restarts even when already current. An older version is refused. If the command line cannot be confirmed, it does not kill the process. version --check does not restart)\n  onboard:  xylem setup --agent claude|codex|opencode|omp [--model auto] [--dry-run] [--yes]\n  inspect:  xylem status / xylem agents\n  interact: xylem tui (pick an agent and model; --gateway remembers the address, and the address box accepts paste)\n  migrate:  xylem migrate-data [--apply] (sort the old ~/.xylem into the client and server roots)\n  language: xylem lang [zh|en]",
	"cmd.serve.short":           "run the gateway in the foreground and write no state (listens on :10178 by default)",
	"cmd.serve.addr":            "listen address, e.g. :10178 or 127.0.0.1:8080",
	"cmd.gateway.short":         "manage the local background gateway: start, stop, reload, restart (dev machines only; production deploys with make deploy)",
	"cmd.gateway.start.short":   "start the local gateway in the background",
	"cmd.gateway.stop.short":    "stop the recorded local gateway",
	"cmd.gateway.reload.short":  "ask the recorded local gateway to re-read config without replacing the process",
	"cmd.gateway.restart.short": "stop the recorded local gateway, then start it again on the same address",
	"cmd.docker.short":          "start the gateway in Docker from a local image (dev machines only; production deploys with make deploy)",
	"cmd.docker.port":           "host port, 10178 by default; the container still listens on 10178",
	"cmd.docker.image":          "local image tag, xylem-gateway:stable by default, never pushed",
	"cmd.docker.data":           "data directory, mounted at /home/xylem/.xylem in the container",
	"cmd.docker.name":           "container name, xylem-gateway by default",
	"cmd.docker.dry_run":        "print the start plan only; do not download, build, or create a container",
	"cmd.tui.short":             "interactive UI: pick an agent and model, then write config",
	"cmd.tui.flag_gateway":      "gateway address. Specifying it once remembers it, so the next run can omit it; specifying it again changes it. The address box accepts paste",
	"cmd.tui.long":              "Interactive UI: pick an agent and model, then write config.\n\nSpecifying --gateway once remembers it, so the next xylem tui can omit it; specifying it again changes the saved address. When none was saved, XYLEM_GATEWAY_URL is used, otherwise http://127.0.0.1:10178. Those defaults are not written.\nThe address box accepts paste. Press Enter to connect.",
	"cmd.setup.short":           "write agent config (Claude Code / Codex CLI)",
	"cmd.status.short":          "show gateway status, models and current agent config",
	"cmd.agents.short":          "list supported agents and detection results",
	"cmd.version.short":         "print the version; --check only checks, with no upgrade and no restart",
	"cmd.upgrade.short":         "same as update. gateway and a version may be given in either order",
	"cmd.update.short":          "upgrade the binary. gateway restarts a still-running recorded gateway even when already current; a version is optional",
	"cmd.migrate.short":         "sort files from the old ~/.xylem into the client and server roots (dry run by default)",
	"cmd.update.long": `Same command as upgrade. gateway and the version may be given in either order.

With no arguments: download and replace the binary only when a newer release exists, then restart a recorded gateway that is still running. When this binary is already current, stop without restarting.

gateway: bring the binary up to the latest release first (skip the download when it is already current), then restart the still-running gateway in the state file so it uses the current binary. A local gateway is started in the background; a container gateway rebuilds the local image and replaces only the container labeled xylem.gateway=1.

A version must look like 2.10.2 or v2.10.2. It is downloaded only when it is newer than this binary. An older version is refused: nothing is downloaded and nothing is restarted. When gateway is set and the target is already this version, nothing is downloaded and the recorded gateway is still restarted if it is running.

No state, a state that does not match, or a gateway that is not running: only the binary is handled, and the command says to restart manually. The gateway is not started, and other containers are not stopped or deleted.
These names are refused: xylem-gateway-gateway-1, xylem-kq-db.
On Windows, when the process command line cannot be read, the command does not kill by pid. It upgrades the binary and says to restart manually.
xylem version --check only checks. It does not upgrade and it does not restart.`,
	"cmd.lang.short": "show or set the UI language (zh / en)",
	"cmd.lang.use":   "zh or en; omit to show the current setting",
	"cmd.flag_lang":  "output language: zh or en (follows the system by default)",

	// bili (billion-context) compression chain, read-only status
	"cmd.bili.short":             "inspect or deploy the billion-context compression proxy",
	"cmd.bili.long":              "status is a read-only probe: it reports the shared instance on 127.0.0.1:8787 and the xylem-owned one on 127.0.0.1:18790 separately (each absent or up <version>), then a routing line saying which one is actually used (reuse wins); when the owned config exists it also reports the window declaration. deploy reuses the shared instance when it is already running and writes nothing; otherwise it starts an xylem-bili service on 18790 with its own config at ~/.config/billion-context/xylem.json and declares the selected model's context window (--window N sets it explicitly; an unresolvable window is a warning, never a silent skip). The owned instance uses its own session store, sessions-xylem, and never shares 8787's. stop only stops xylem-bili and never touches the shared instance on 8787.",
	"bili.status.mode":           "mode: %s",
	"bili.status.origin":         "origin: %s",
	"bili.status.version":        "version: %s",
	"bili.status.unknown":        "(unknown)",
	"bili.status.hint":           "hint: %s",
	"bili.status.shared":         "shared: %s (127.0.0.1:8787)",
	"bili.status.own":            "own: %s (127.0.0.1:18790)",
	"bili.status.absent":         "absent",
	"bili.status.up":             "up %s",
	"bili.status.routing":        "routing: %s",
	"bili.status.routing_reuse":  "reusing the shared instance %s (reuse wins)",
	"bili.status.routing_own":    "the xylem-owned instance %s",
	"bili.status.routing_direct": "direct to the gateway, no compression",
	"bili.status.window":         "window: providers[%s].models[%s].context = %d",
	"bili.status.window_missing": "window: not declared (providers[%s].models[%s] has no context; rerun xylem bili deploy --own, or pass --window N)",
	"bili.unknown_action":        "unknown bili action %q (use: status / deploy / stop)",

	// bili deploy / stop
	"bili.deploy.flag_dry":            "print the files and commands only; write and run nothing",
	"bili.deploy.flag_own":            "deploy the xylem-owned instance on 18790 even when the shared instance on 8787 is running",
	"bili.deploy.reuse":               "reusing the shared instance already running at %s; nothing is written and no service is touched",
	"bili.deploy.running":             "the xylem-owned instance is already running (%s, version %s); nothing to deploy",
	"bili.deploy.dryrun":              "dry run: the files below are not written and the commands are not run",
	"bili.deploy.summary":             "config %s · port %d · service %s",
	"bili.deploy.config_written":      "wrote the dedicated config %s",
	"bili.deploy.config_kept":         "kept the existing config %s (unchanged)",
	"bili.deploy.starting":            "registering and starting xylem-bili …",
	"bili.deploy.unit_dryrun":         "unit file that would be written: %s",
	"bili.deploy.flag_gateway":        "gateway the agents connect to; its origin becomes the providers key in the bili config",
	"bili.deploy.flag_window":         "explicit context window (tokens) to declare; skips the /v1/models probe and the local model table",
	"bili.deploy.window_unresolved":   "these routable models have no known window: %s; the declared %d is a lower bound that may be too high (taken from the known minimum and the table's auto row) — pass --window N to pin it exactly",
	"bili.deploy.window_dryrun":       "would also declare providers[%s].models[%s].context in the bili config (dry run writes nothing)",
	"bili.deploy.window_skipped":      "could not read the gateway model list, skipping the window declaration (deploy continues): %v",
	"bili.deploy.window_unknown":      "neither the gateway nor the local model table knows a window, so providers[%s] has no context declaration; bili falls back to its own default and compression may trigger off-target. Declare it explicitly: xylem bili deploy --own --window N",
	"bili.deploy.window_override":     "--window given, skipping the /v1/models probe",
	"bili.deploy.sessions_added":      "added the dedicated session store to the existing config %s (sessions.dir = %s); every other key is unchanged",
	"bili.deploy.window_failed":       "failed to write the window declaration: %v",
	"bili.deploy.window_declared":     "declared providers[%s].models[%s].context = %d (source %s)",
	"bili.deploy.window_kept":         "providers[%s].models[%s].context is already %d, unchanged",
	"bili.deploy.window_timeout":      "window declaration refresh timed out (continuing anyway)",
	"bili.deploy.unit_written":        "wrote the unit file %s",
	"bili.deploy.systemctl_failed":    "systemctl --user failed: %v",
	"bili.deploy.launchctl_failed":    "launchctl failed: %v",
	"bili.deploy.not_ready":           "%s did not answer within 5s; check the service log and retry",
	"bili.deploy.ready":               "xylem-bili is ready: %s (version %s)",
	"bili.deploy.windows_unsupported": "Windows cannot deploy xylem-bili automatically; start it with the commands above",
	"bili.deploy.windows_manual":      "manual start: make sure %s exists (port %d), then run:",
	"bili.stop.dryrun":                "dry run: the commands below are not run",
	"bili.stop.done":                  "stopped and disabled xylem-bili",
	"bili.stop.purged":                "removed the unit file and the dedicated config %s",
	"bili.stop.systemctl_failed":      "systemctl --user failed: %v",
	"bili.stop.flag_purge":            "also remove the unit file and the dedicated config (never the shared instance on 8787)",
	"bili.stop.windows_manual":        "on Windows, end the bili process yourself; xylem never stops a service",

	"gw.connect_failed":     "cannot reach gateway %s: %v",
	"gw.health_failed":      "gateway health check failed %d: %s",
	"gw.models_failed":      "failed to read models %d: %s",
	"verify.claude":         `claude -p "reply with exactly: ok"`,
	"verify.hermes":         `hermes chat -q "reply with exactly: ok"`,
	"verify.hermes_restart": "The running hermes-gateway still has the old config. Run hermes gateway restart yourself for session_affinity_header to take effect.",
	"verify.codex":          `codex exec "reply with exactly: ok"`,
	"verify.opencode":       `opencode run "reply with exactly: ok"`,
	"verify.omp":            `omp -p "reply with exactly: ok"`,

	// fallback (failure-aware rerouting)
	"fallback.reason.rate_limited":    "rate limited (429)",
	"fallback.reason.quota_exceeded":  "quota exhausted",
	"fallback.reason.capacity":        "model at capacity (503/529)",
	"fallback.reason.upstream_5xx":    "upstream 5xx",
	"fallback.reason.network":         "network error / timeout",
	"fallback.reason.client_error":    "request error (not rerouted)",
	"fallback.reason.budget_exceeded": "estimated allowance exceeded (ordering only)",
	"fallback.note":                   "Counted from this gateway's own request ledger. Allowances are estimated from the tokens the ledger has seen — no vendor exposes a real balance API, so treat the numbers as a reference.",
}
