package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/eomecon/xylem/internal/i18n"
)

var (
	stTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#a78bfa"))
	stDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("#6b7280"))
	stText  = lipgloss.NewStyle().Foreground(lipgloss.Color("#e5e7eb"))
	stSel   = lipgloss.NewStyle().Foreground(lipgloss.Color("#a78bfa")).Bold(true)
	stOK    = lipgloss.NewStyle().Foreground(lipgloss.Color("#4ade80"))
	stBad   = lipgloss.NewStyle().Foreground(lipgloss.Color("#f87171"))
	stWarn  = lipgloss.NewStyle().Foreground(lipgloss.Color("#fbbf24"))
	stBox   = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2a2a33")).
		Padding(0, 2)
)

type stage int

const (
	stLoading stage = iota
	stNeedKey
	stGateway
	stAgent
	stModel
	stCompress
	stConfirm
	stApplying
	stInstalling
	stDone
	stFailed
)

type loadedMsg struct {
	models   []ModelInfo
	statuses []AgentStatus
	err      error
}

type installDoneMsg struct {
	index int
	err   error
}

// installHintMsg carries a "no CLI installer here" message (opencode on Windows).
type installHintMsg struct {
	hint string
}

type appliedMsg struct {
	res *ApplyResult
	err error
}

// compressProbeMsg carries the billion-context probe taken when the model step
// is confirmed. It is delivered as a message so the probe runs off the Update
// goroutine and a slow origin cannot freeze the key handler.
type compressProbeMsg struct {
	status CompressStatus
}

// biliDeployDoneMsg reports the outcome of the explicit deploy action launched
// from the compress stage.
type biliDeployDoneMsg struct {
	err error
}

// windowRefreshMsg carries the result of the owned-instance window refresh. A
// failure is informational: the stage still lets the user continue.
type windowRefreshMsg struct {
	changed bool
	err     error
	ctx     int
}

type tui struct {
	gw      *Gateway
	key     string
	keyFrom string
	keyBuf  string
	gwBuf   string

	agents   []Agent
	statuses []AgentStatus
	models   []ModelInfo

	installName string
	installErr  error
	installHint string

	aIdx int
	mIdx int

	st  stage
	err error
	res *ApplyResult

	// compress is the last billion-context probe, taken when the model is
	// confirmed; agentBaseURL is the gateway address written into agent configs
	// (the proxy URL when compression is deployed, the direct gateway otherwise).
	// gw.BaseURL stays direct: it is what Health/Models probe and what
	// tui-gateway remembers.
	compress     CompressStatus
	agentBaseURL string

	// windowText is the owned-instance window refresh result shown on the
	// compress stage; windowErr is a warning that never blocks Enter.
	windowText string
	windowErr  error

	width, height int
}

func newTUI(gw *Gateway, key, keyFrom string) *tui {
	return &tui{gw: gw, key: key, keyFrom: keyFrom, agents: Agents(), st: stLoading}
}

func loadCmd(gw *Gateway) tea.Cmd {
	return func() tea.Msg {
		if err := gw.Health(); err != nil {
			return loadedMsg{err: err}
		}
		models, err := gw.Models()
		return loadedMsg{models: models, statuses: agentStatuses(), err: err}
	}
}

// agentStatuses probes every agent once per load; upstream lookups run in
// parallel so a slow registry does not stall the list.
func agentStatuses() []AgentStatus {
	agents := Agents()
	out := make([]AgentStatus, len(agents))
	var wg sync.WaitGroup
	for i, a := range agents {
		wg.Add(1)
		go func(i int, a Agent) {
			defer wg.Done()
			out[i] = a.Status()
		}(i, a)
	}
	wg.Wait()
	return out
}

func installCmd(index int, a Agent) tea.Cmd {
	cmd, hint := a.InstallCommand()
	if cmd == nil {
		return func() tea.Msg { return installHintMsg{hint: hint} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return installDoneMsg{index: index, err: err}
	})
}

func applyCmd(a Agent, opts ApplyOptions) tea.Cmd {
	return func() tea.Msg {
		res, err := a.Apply(opts)
		return appliedMsg{res: res, err: err}
	}
}

// probeCompressCmd runs the billion-context probe off the update loop. The
// budget is deliberately short: the stage has to move on even when both ports
// are firewalled rather than refused.
func probeCompressCmd() tea.Cmd {
	return func() tea.Msg {
		return compressProbeMsg{status: ProbeCompressWithin(time.Second)}
	}
}

// refreshWindowFn is the TUI's window refresh; a variable so tests can inject
// a failure without a gateway or a bili config file.
var refreshWindowFn = refreshOwnWindow

// windowRefreshCmd refreshes the owned instance's declaration off the update
// loop. It is bounded like the probe: a gateway that hangs must not hold the
// stage open.
func windowRefreshCmd(gatewayURL string) tea.Cmd {
	return func() tea.Msg {
		type result struct {
			changed bool
			ctx     int
			err     error
		}
		done := make(chan result, 1)
		go func() {
			changed, ctx, err := refreshWindowFn(gatewayURL)
			done <- result{changed: changed, ctx: ctx, err: err}
		}()
		select {
		case r := <-done:
			return windowRefreshMsg{changed: r.changed, ctx: r.ctx, err: r.err}
		case <-time.After(time.Second):
			return windowRefreshMsg{err: errors.New(i18n.T("bili.deploy.window_timeout"))}
		}
	}
}

// biliDeployCmd runs `xylem bili deploy --own` in the terminal, like the agent
// installer: the user sees the real output and the TUI resumes afterwards.
func biliDeployCmd() tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return biliDeployDoneMsg{err: err} }
	}
	cmd := exec.Command(exe, "bili", "deploy", "--own")
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return biliDeployDoneMsg{err: err}
	})
}

func (m *tui) Init() tea.Cmd { return loadCmd(m.gw) }

func (m *tui) statusAt(i int) AgentStatus {
	if i < len(m.statuses) {
		return m.statuses[i]
	}
	return AgentStatus{}
}

func (m *tui) alias() string {
	if m.mIdx == 0 {
		return AutoAlias
	}
	if m.mIdx-1 < len(m.models) {
		return m.models[m.mIdx-1].Name
	}
	return AutoAlias
}

func (m *tui) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case loadedMsg:
		if msg.err != nil {
			m.err = msg.err
			// 连接失败（网关不在 127）→ 让用户填地址；其他错误（认证/HTTP）→ 走原有路径
			var ce *ConnectError
			if errors.As(msg.err, &ce) && m.key == "" {
				m.st = stGateway
				return m, nil
			}
			if m.key == "" {
				m.st = stNeedKey
			} else {
				m.st = stFailed
			}
			return m, nil
		}
		m.models = msg.models
		m.statuses = msg.statuses
		m.st = stAgent
		m.err = nil
		return m, nil

	case installHintMsg:
		m.installErr = nil
		m.installHint = msg.hint
		m.st = stAgent
		return m, nil

	case installDoneMsg:
		if msg.err != nil {
			m.installErr = msg.err
			m.st = stAgent
			return m, nil
		}
		m.installErr = nil
		m.installHint = ""
		m.st = stLoading
		return m, loadCmd(m.gw)

	case appliedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.st = stFailed
			return m, nil
		}
		m.res = msg.res
		m.st = stDone
		return m, nil

	case compressProbeMsg:
		if m.st != stCompress {
			// The user left the stage before the probe finished; the answer is
			// still useful only if they come back, and they cannot.
			return m, nil
		}
		m.compress = msg.status
		m.windowText = ""
		m.windowErr = nil
		if m.compress.Enabled() {
			m.agentBaseURL = ProxyGatewayURL(m.compress, m.gw.BaseURL)
		} else {
			m.agentBaseURL = m.gw.BaseURL
		}
		if m.compress.Mode == compressModeOwn {
			// The owned instance's window may be stale from an older model set;
			// refresh it in the background so the stage still responds.
			return m, windowRefreshCmd(m.gw.BaseURL)
		}
		return m, nil

	case windowRefreshMsg:
		if m.st != stCompress {
			return m, nil
		}
		if msg.err != nil {
			m.windowErr = msg.err
			m.windowText = ""
			return m, nil
		}
		m.windowErr = nil
		if msg.changed {
			m.windowText = i18n.Tf("tui.compress_window_declared", msg.ctx)
		} else {
			m.windowText = i18n.T("tui.compress_window_unchanged")
		}
		return m, nil

	case biliDeployDoneMsg:
		// Re-probe after the deploy so the same stage shows the new state.
		m.compress = CompressStatus{Mode: compressModeAbsent}
		m.agentBaseURL = m.gw.BaseURL
		if msg.err != nil {
			m.installErr = msg.err
		} else {
			m.installErr = nil
		}
		return m, probeCompressCmd()

	case tea.PasteMsg:
		// Only the gateway address field accepts paste. The key field is unchanged.
		if m.st != stGateway {
			return m, nil
		}
		m.gwBuf += sanitizeGatewayPaste(msg.Content)
		return m, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			if m.st != stNeedKey && m.st != stGateway {
				return m, tea.Quit
			}
		case "esc":
			switch m.st {
			case stGateway:
				m.st = stFailed
				return m, nil
			case stModel:
				m.st = stAgent
			case stCompress:
				// Same rule as the other input stages: Esc moves forward with
				// the direct gateway, it does not fail the run.
				m.agentBaseURL = m.gw.BaseURL
				m.st = stConfirm
			case stConfirm:
				m.st = stModel
			case stDone, stFailed:
				return m, tea.Quit
			}
			return m, nil
		}

		switch m.st {
		case stNeedKey:
			switch msg.String() {
			case "enter":
				m.key = strings.TrimSpace(m.keyBuf)
				m.gw.APIKey = m.key
				m.keyFrom = i18n.T("common.manual")
				m.st = stLoading
				return m, loadCmd(m.gw)
			case "backspace":
				if len(m.keyBuf) > 0 {
					m.keyBuf = m.keyBuf[:len(m.keyBuf)-1]
				}
			default:
				if msg.Text != "" {
					m.keyBuf += msg.Text
				}
			}
			return m, nil

		case stGateway:
			switch msg.String() {
			case "enter":
				return m.confirmGateway()
			case "backspace":
				if len(m.gwBuf) > 0 {
					m.gwBuf = m.gwBuf[:len(m.gwBuf)-1]
				}
			default:
				if msg.Text != "" {
					m.gwBuf += msg.Text
				}
			}
			return m, nil

		case stAgent:
			switch msg.String() {
			case "up", "k":
				if m.aIdx > 0 {
					m.aIdx--
				}
			case "down", "j":
				if m.aIdx < len(m.agents)-1 {
					m.aIdx++
				}
			case "enter", "right", "l":
				if m.aIdx < len(m.statuses) {
					st := m.statuses[m.aIdx]
					if !st.Installed || st.Outdated {
						m.installName = m.agents[m.aIdx].Name
						m.installErr = nil
						m.installHint = ""
						m.st = stInstalling
						return m, installCmd(m.aIdx, m.agents[m.aIdx])
					}
				}
				m.st = stModel
			}
			return m, nil

		case stInstalling:
			return m, nil

		case stModel:
			switch msg.String() {
			case "up", "k":
				if m.mIdx > 0 {
					m.mIdx--
				}
			case "down", "j":
				if m.mIdx < len(m.models) {
					m.mIdx++
				}
			case "enter", "right", "l":
				// Probe first, in a command so a slow port cannot hold the
				// key handler; the stage shows "probing" until the answer lands.
				m.compress = CompressStatus{Mode: compressModeAbsent}
				m.agentBaseURL = m.gw.BaseURL
				m.st = stCompress
				return m, probeCompressCmd()
			}
			return m, nil

		case stCompress:
			switch msg.String() {
			case "enter":
				if !m.compress.Enabled() {
					m.agentBaseURL = m.gw.BaseURL
				}
				m.st = stConfirm
			case "d":
				// Only offered when nothing is deployed and the runtime exists;
				// pressing it is the user's explicit consent to deploy.
				if m.compress.Mode == compressModeAbsent && m.compress.RuntimeOK {
					return m, biliDeployCmd()
				}
			}
			return m, nil

		case stConfirm:
			if msg.String() == "enter" {
				m.st = stApplying
				base := m.agentBaseURL
				if base == "" {
					base = m.gw.BaseURL
				}
				opts := ApplyOptions{
					GatewayURL: base,
					APIKey:     m.key,
					Model:      m.alias(),
					MaxContext: 0,
				}
				if m.mIdx == 0 {
					opts.Model = "auto"
				}
				// Recomputed here: the user can change the model after the list loads.
				opts.MaxContext, opts.MaxOutput, _ = WindowFor(opts.Model, m.models)
				return m, applyCmd(m.agents[m.aIdx], opts)
			}
			return m, nil

		case stDone, stFailed:
			if msg.String() == "enter" {
				return m, tea.Quit
			}
			return m, nil
		}
	}
	return m, nil
}

// confirmGateway applies the address field.
// A blank field still connects to the current default and is not stored.
// A valid http/https address is stored before the connection attempt, so a
// later dial failure does not erase it. An invalid address is not stored.
// When the config directory cannot be written, storing only warns: the
// address still connects, the same rule as ResolveTUIGateway.
func (m *tui) confirmGateway() (tea.Model, tea.Cmd) {
	raw := m.gwBuf
	if strings.TrimSpace(raw) == "" {
		m.gw.BaseURL = NormalizeGatewayURL("")
		m.err = nil
		m.st = stLoading
		return m, loadCmd(m.gw)
	}
	url, err := acceptGatewayURL(raw)
	if err != nil {
		m.err = err
		return m, nil
	}
	if err := saveTUIGateway(url); err != nil {
		tuiWarnf(i18n.Tf("tui.gateway_not_saved", url, err))
	}
	m.gw.BaseURL = url
	m.err = nil
	m.st = stLoading
	return m, loadCmd(m.gw)
}

func (m *tui) header() string {
	line := stTitle.Render("XYLEM") + stDim.Render("  ·  gateway onboarding")
	status := stDim.Render(m.gw.BaseURL + "  ")
	if m.st == stLoading {
		status += stWarn.Render(i18n.T("tui.connecting"))
	} else if (m.st == stFailed || m.st == stGateway) && m.err != nil {
		status += stBad.Render(i18n.T("tui.unavailable"))
	} else {
		status += stOK.Render(i18n.T("tui.online"))
	}
	keyInfo := stDim.Render(i18n.T("tui.key"))
	if m.key == "" {
		keyInfo += stWarn.Render(i18n.T("common.not_set"))
	} else {
		keyInfo += stOK.Render(i18n.T("common.configured")) + stDim.Render(" ("+m.keyFrom+")")
	}
	return line + "\n" + status + "\n" + keyInfo
}

func (m *tui) View() tea.View {
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n\n")

	switch m.st {
	case stLoading:
		b.WriteString(stDim.Render(i18n.T("tui.loading")))

	case stNeedKey:
		b.WriteString(stWarn.Render(i18n.T("tui.need_key")) + "\n\n")
		if m.err != nil {
			b.WriteString(stBad.Render(m.err.Error()) + "\n\n")
		}
		shown := strings.Repeat("•", len(m.keyBuf))
		b.WriteString(stText.Render("key: ") + shown + stSel.Render("▌") + "\n\n")
		b.WriteString(stDim.Render(i18n.T("tui.key_hint")))

	case stGateway:
		b.WriteString(stWarn.Render(i18n.T("tui.gateway_prompt")) + "\n\n")
		if m.err != nil {
			b.WriteString(stBad.Render(m.err.Error()) + "\n\n")
		}
		b.WriteString(stText.Render("gateway: ") + m.gwBuf + stSel.Render("▌") + "\n\n")
		b.WriteString(stDim.Render(i18n.T("tui.gateway_hint")))

	case stAgent:
		b.WriteString(stSel.Render(i18n.T("tui.step_agent")) + "\n\n")
		for i, a := range m.agents {
			st := m.statusAt(i)
			state := stBad.Render(i18n.T("agents.mark_missing")) + "  " + stSel.Render(i18n.T("tui.press_install"))
			if st.Outdated {
				state = stWarn.Render(i18n.Tf("tui.update_available", st.Latest)) + "  " + stSel.Render(i18n.T("tui.update_hint"))
			} else if st.Installed {
				state = stOK.Render("✓ " + st.Version)
				if st.Version == "" {
					state = stOK.Render(i18n.T("agents.mark_installed_bare"))
				}
			}
			curModel, _ := a.Current()
			cur := ""
			if curModel != "" {
				cur = stDim.Render(i18n.T("tui.current") + curModel)
			}
			row := fmt.Sprintf("%-14s %-22s %s%s", a.Name, a.Desc, state, cur)
			if i == m.aIdx {
				b.WriteString(stSel.Render("› ") + stText.Render(row) + "\n")
			} else {
				b.WriteString("  " + stDim.Render(row) + "\n")
			}
		}
		if m.installErr != nil {
			b.WriteString("\n" + stBad.Render(i18n.Tf("tui.install_failed", m.installErr)))
		} else if m.installHint != "" {
			b.WriteString("\n" + stWarn.Render(m.installHint))
		}
		b.WriteString("\n" + stDim.Render(i18n.T("tui.nav_agent")))

	case stModel:
		b.WriteString(stSel.Render(i18n.T("tui.step_model")) + stDim.Render("   →  "+m.agents[m.aIdx].Name) + "\n\n")
		rows := []string{}
		autoLabel := i18n.T("tui.auto_label")
		rows = append(rows, autoLabel)
		for _, mo := range m.models {
			label := fmt.Sprintf("%-34s q%.2f c%.4f %dms", mo.Ref(), mo.Quality, mo.Cost, mo.LatencyMs)
			rows = append(rows, label)
		}
		start := 0
		if m.mIdx > 11 {
			start = m.mIdx - 11
		}
		for i := start; i < len(rows) && i < start+12; i++ {
			if i == m.mIdx {
				b.WriteString(stSel.Render("› "+rows[i]) + "\n")
			} else {
				b.WriteString("  " + stText.Render(rows[i]) + "\n")
			}
		}
		b.WriteString("\n" + stDim.Render(i18n.T("tui.nav_model")))

	case stCompress:
		b.WriteString(stSel.Render(i18n.T("tui.step_compress")) + "\n\n")
		var body string
		switch {
		case m.compress.Mode == "":
			// The probe is still in flight; nothing is known yet, so neither
			// "deployed" nor "absent" would be honest.
			body = stDim.Render(i18n.T("tui.compress_probing"))
		case m.compress.Mode == compressModeReuse:
			body = stOK.Render(i18n.Tf("tui.compress_reuse", m.compress.Origin, orUnknown(m.compress.Version)))
		case m.compress.Mode == compressModeOwn:
			body = stOK.Render(i18n.Tf("tui.compress_own", m.compress.Origin, orUnknown(m.compress.Version)))
		default:
			body = stWarn.Render(i18n.T("tui.compress_absent"))
			if m.compress.RuntimeHint != "" {
				body += "\n" + stDim.Render(m.compress.RuntimeHint)
			}
		}
		b.WriteString(body + "\n\n")
		if m.compress.Enabled() {
			b.WriteString(stDim.Render(i18n.Tf("tui.compress_via", ProxyGatewayURL(m.compress, m.gw.BaseURL))))
			b.WriteString("\n")
		}
		if m.windowText != "" {
			b.WriteString(stDim.Render(m.windowText) + "\n")
		}
		if m.windowErr != nil {
			b.WriteString(stWarn.Render(i18n.Tf("tui.compress_window_warn", m.windowErr)) + "\n")
		}
		if m.installErr != nil {
			b.WriteString("\n" + stBad.Render(i18n.Tf("tui.install_failed", m.installErr)))
		}
		if m.compress.Mode == compressModeAbsent && m.compress.RuntimeOK {
			b.WriteString("\n" + stSel.Render(i18n.T("tui.compress_deploy_hint")))
		}
		b.WriteString("\n" + stDim.Render(i18n.T("tui.compress_skip")))

	case stConfirm:
		a := m.agents[m.aIdx]
		b.WriteString(stSel.Render(i18n.T("tui.step_confirm")) + "\n\n")
		modelLabel := m.alias()
		if m.mIdx == 0 {
			modelLabel = i18n.T("tui.confirm_auto")
		}
		b.WriteString(stText.Render("Agent : ") + a.Name + "\n")
		b.WriteString(stText.Render(i18n.T("tui.field_model")) + modelLabel + "\n")
		b.WriteString(stText.Render(i18n.T("tui.field_gateway")) + m.gw.BaseURL + "\n")
		if m.compress.Enabled() {
			b.WriteString(stText.Render(i18n.T("tui.field_compress")) + i18n.Tf("tui.confirm_via_compress", m.agentBaseURL) + "\n")
		} else {
			b.WriteString(stText.Render(i18n.T("tui.field_compress")) + i18n.T("tui.confirm_direct") + "\n")
		}
		b.WriteString(stText.Render(i18n.T("tui.field_file")) + a.ConfigAt() + "\n")
		if m.mIdx > 0 {
			winCtx, winOut, _ := WindowFor(m.alias(), m.models)
			if winCtx > 0 {
				b.WriteString(stText.Render(i18n.T("tui.field_context")) + i18n.Tf("tui.confirm_ctx", winCtx, winOut) + "\n")
			}
		}
		b.WriteString("\n" + stWarn.Render(i18n.T("tui.confirm_warn")) + "\n\n")
		b.WriteString(stDim.Render(i18n.T("tui.confirm_hint")))

	case stApplying:
		b.WriteString(stDim.Render(i18n.T("tui.writing")))

	case stInstalling:
		b.WriteString(stSel.Render(i18n.Tf("tui.installing", m.installName)) + "\n\n")
		b.WriteString(stDim.Render(i18n.T("tui.installing_hint")))

	case stDone:
		b.WriteString(stOK.Render(i18n.T("tui.done")) + "\n\n")
		if m.res != nil {
			b.WriteString(stText.Render(i18n.T("tui.file")) + m.res.Path + "\n\n")
			for _, c := range m.res.Changes {
				b.WriteString(stDim.Render("  · ") + stText.Render(c) + "\n")
			}
			b.WriteString("\n" + stText.Render(i18n.T("tui.verify")) + stSel.Render(m.res.Verify) + "\n")
		}
		b.WriteString("\n" + stDim.Render(i18n.T("tui.enter_exit")))

	case stFailed:
		b.WriteString(stBad.Render(i18n.T("tui.failed")) + "\n\n")
		if m.err != nil {
			b.WriteString(stText.Render(m.err.Error()) + "\n")
		}
		b.WriteString("\n" + stDim.Render(i18n.T("tui.failed_hint")))
	}

	view := tea.NewView(stBox.Render(b.String()) + "\n")
	view.AltScreen = true
	return view
}

func RunTUI(gatewayURL string) error {
	key, keyFrom := ResolveToken()
	// 没有 token 时自动走设备登录：用户不必知道密钥存在，浏览器点一下即可。
	// 网关不可达时 login 失败，回退到 TUI 内原有的填地址/手输流程。
	if key == "" {
		if RunLogin([]string{"--gateway", gatewayURL}) == 0 {
			key, keyFrom = ResolveToken()
		}
	}
	gw := NewGateway(NormalizeGatewayURL(gatewayURL), key)
	p := tea.NewProgram(newTUI(gw, key, keyFrom))
	_, err := p.Run()
	return err
}
