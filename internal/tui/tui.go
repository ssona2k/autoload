// Package tui renders a bootstrap live with Bubble Tea: control node info,
// every Ansible task with its status, and the idempotency verdict.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"autoload/internal/app"
	"autoload/internal/runner"
)

var (
	cAccent = lipgloss.Color("99")
	cGreen  = lipgloss.Color("42")
	cAmber  = lipgloss.Color("214")
	cRed    = lipgloss.Color("203")
	cDim    = lipgloss.Color("245")
	cFaint  = lipgloss.Color("240")

	sBadge   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("231")).Background(cAccent).Padding(0, 1)
	sBold    = lipgloss.NewStyle().Bold(true)
	sDim     = lipgloss.NewStyle().Foreground(cDim)
	sFaint   = lipgloss.NewStyle().Foreground(cFaint)
	sLabel   = lipgloss.NewStyle().Foreground(cDim).Width(14)
	sOK      = lipgloss.NewStyle().Foreground(cGreen)
	sChanged = lipgloss.NewStyle().Foreground(cAmber)
	sFailed  = lipgloss.NewStyle().Foreground(cRed)
	sNote    = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	sBox     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 2)
)

// Run shows the TUI while app.Run does the work in the background.
func Run(ctx context.Context, o app.Options) app.Result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(cAccent)))
	p := tea.NewProgram(model{cancel: cancel, spin: sp, started: time.Now()})

	results := make(chan app.Result, 1)
	go func() { results <- app.Run(ctx, o, func(m any) { p.Send(m) }) }()

	_, err := p.Run()
	cancel() // stops ansible if the user quit early; no-op after a normal finish
	res := <-results
	if err != nil && res.Err == nil {
		res.Err = err
	}
	return res
}

type runView struct {
	n     int
	title string
	state *runner.State
	start time.Time
	took  time.Duration
	done  bool
	err   error
	tail  []string // last raw output lines, shown on failure
}

type model struct {
	cancel   context.CancelFunc
	spin     spinner.Model
	width    int
	height   int
	started  time.Time
	finished time.Time

	platform     string
	ansible      string
	installed    bool
	installing   bool
	installVia   string
	installLine  string
	installTail  []string
	installErr   error
	installStart time.Time
	installTook  time.Duration

	workdir  string
	embedded bool

	runs    []*runView
	done    bool
	aborted bool
	res     app.Result
}

func (m model) Init() tea.Cmd { return m.spin.Tick }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.aborted = true
			m.cancel()
			return m, tea.Quit
		case "q", "esc":
			if m.done {
				return m, tea.Quit
			}
		}
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case app.PlatformMsg:
		m.platform = msg.Platform.String()
	case app.InstallStartMsg:
		m.installing, m.installVia, m.installStart = true, msg.Method, time.Now()
	case app.InstallLineMsg:
		if s := strings.TrimSpace(msg.Line); s != "" {
			m.installLine = s
			m.installTail = append(m.installTail, s)
			if len(m.installTail) > 10 {
				m.installTail = m.installTail[len(m.installTail)-10:]
			}
		}
	case app.InstallDoneMsg:
		m.installing, m.installTook, m.installErr = false, msg.Took, msg.Err
	case app.AnsibleMsg:
		m.ansible, m.installed = msg.Version, msg.Installed
	case app.WorkdirMsg:
		m.workdir, m.embedded = msg.Dir, msg.Embedded
	case app.RunStartMsg:
		m.runs = append(m.runs, &runView{n: msg.N, title: msg.Title, state: runner.NewState(), start: time.Now()})
	case app.RunLineMsg:
		if r := m.run(msg.N); r != nil {
			if s := strings.TrimSpace(msg.Line); s != "" && strings.Trim(s, "*") != "" {
				r.tail = append(r.tail, s)
				if len(r.tail) > 10 {
					r.tail = r.tail[len(r.tail)-10:]
				}
			}
		}
	case app.RunEventMsg:
		if r := m.run(msg.N); r != nil {
			r.state.Apply(msg.Event)
		}
	case app.RunDoneMsg:
		if r := m.run(msg.N); r != nil {
			r.done, r.took, r.err = true, time.Since(r.start), msg.Err
		}
	case app.DoneMsg:
		m.done, m.res, m.finished = true, msg.Result, time.Now()
		return m, tea.Quit
	}
	return m, nil
}

func (m model) run(n int) *runView {
	for _, r := range m.runs {
		if r.n == n {
			return r
		}
	}
	return nil
}

// ---------------------------------------------------------------- view

func (m model) View() string {
	width, height := m.width, m.height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 40
	}

	top := []string{
		"",
		" " + sBadge.Render("autoload") + "  " + sDim.Render("empty Debian → dashboard server, configured by Ansible"),
		"",
		m.row("Control node", orWaiting(m.platform, m.spin.View())),
		m.row("Ansible", m.ansibleValue()),
	}
	if m.workdir != "" {
		src := "from --dir"
		if m.embedded {
			src = "embedded"
		}
		top = append(top, m.row("Playbook", sDim.Render(src+" → ")+sFaint.Render(m.workdir)))
	}
	top = append(top, "")

	// Finished runs collapse to a summary; the live run shows its task list.
	var mid []string
	var live *runView
	for _, r := range m.runs {
		if !r.done && !m.done {
			live = r
			continue
		}
		mid = append(mid, m.summary(r, width)...)
		mid = append(mid, "")
	}

	bottom := m.footer(width)

	if live == nil {
		return join(top, mid, bottom)
	}
	head := m.liveHeader(live)
	budget := height - lineCount(top) - lineCount(mid) - lineCount(bottom) - 2
	return join(top, mid, []string{head}, m.taskList(live, width, budget), []string{""}, bottom)
}

func (m model) row(label, value string) string {
	return " " + sLabel.Render(label) + value
}

func (m model) ansibleValue() string {
	switch {
	case m.installing:
		line := m.installLine
		if max := 60; len(line) > max {
			line = line[:max] + "…"
		}
		return m.spin.View() + " installing via " + m.installVia + " " +
			sDim.Render(dur(time.Since(m.installStart))) + "\n" + strings.Repeat(" ", 15) + sFaint.Render(line)
	case m.ansible == "":
		return m.spin.View()
	case m.installed:
		return m.ansible + sDim.Render(fmt.Sprintf("  (installed via %s in %s)", m.installVia, dur(m.installTook)))
	default:
		return m.ansible + sDim.Render("  (already installed)")
	}
}

func (m model) liveHeader(r *runView) string {
	total, changed, _ := r.state.Counts()
	return fmt.Sprintf(" %s %s  %s", m.spin.View(), sBold.Render(fmt.Sprintf("Run %d · %s", r.n, r.title)),
		sDim.Render(fmt.Sprintf("%d tasks · %d changed · %s", total, changed, dur(time.Since(r.start)))))
}

func (m model) taskList(r *runView, width, budget int) []string {
	roleW := roleWidth(r.state.Tasks)
	var lines []string
	for _, t := range r.state.Tasks {
		lines = append(lines, m.taskLines(t, roleW, width)...)
	}
	if budget < 3 {
		budget = 3
	}
	if len(lines) > budget {
		hidden := len(lines) - budget + 1
		lines = append([]string{sFaint.Render(fmt.Sprintf("   ⋮ %d earlier", hidden))}, lines[hidden:]...)
	}
	return lines
}

func (m model) taskLines(t *runner.Task, roleW, width int) []string {
	var icon string
	name := t.Name
	switch t.Status {
	case runner.Running:
		icon, name = m.spin.View(), sBold.Render(t.Name)
	case runner.OK:
		icon = sOK.Render("✓")
	case runner.Changed:
		icon = sChanged.Render("●")
	case runner.Failed:
		icon, name = sFailed.Render("✗"), sFailed.Render(t.Name)
	default:
		icon, name = sFaint.Render("○"), sFaint.Render(t.Name)
	}
	if t.Handler {
		name += sFaint.Render(" (handler)")
	}
	role := ""
	if roleW > 0 {
		role = sFaint.Render(fmt.Sprintf("%-*s", roleW, t.Role)) + "  "
	}
	lines := []string{fmt.Sprintf("   %s %s%s", icon, role, name)}

	indent := 6 + roleW
	if roleW > 0 {
		indent += 2
	}
	wrap := lipgloss.NewStyle().Width(max(width-indent-2, 20))
	for _, msg := range t.Msgs {
		style, prefix := sDim, "↳ "
		if t.Status == runner.Failed {
			style = sFailed
		}
		for i, l := range strings.Split(wrap.Render(prefix+msg), "\n") {
			if i >= 6 {
				break
			}
			lines = append(lines, strings.Repeat(" ", indent)+style.Render(strings.TrimRight(l, " ")))
		}
	}
	return lines
}

func (m model) summary(r *runView, width int) []string {
	total, changed, failed := r.state.Counts()
	icon := sOK.Render("✓")
	if r.err != nil || failed > 0 {
		icon = sFailed.Render("✗")
	}
	changedS := sDim.Render(fmt.Sprintf("%d changed", changed))
	if changed > 0 {
		changedS = sChanged.Render(fmt.Sprintf("%d changed", changed))
	}
	failedS := sDim.Render(fmt.Sprintf("%d failed", failed))
	if failed > 0 {
		failedS = sFailed.Render(fmt.Sprintf("%d failed", failed))
	}
	lines := []string{fmt.Sprintf(" %s %s  %s %s %s %s %s",
		icon, sBold.Render(fmt.Sprintf("Run %d · %s", r.n, r.title)),
		sDim.Render(fmt.Sprintf("%d tasks ·", total)), changedS, sDim.Render("·"), failedS,
		sDim.Render("· "+dur(r.took)))}

	// Failed tasks are always listed (with their error); changed ones are capped.
	failedTasks := r.state.Filter(runner.Failed)
	changedTasks := r.state.Filter(runner.Changed)
	roleW := roleWidth(append(append([]*runner.Task{}, failedTasks...), changedTasks...))
	const show = 8
	for i, t := range changedTasks {
		if i == show {
			lines = append(lines, sFaint.Render(fmt.Sprintf("     … and %d more changed", len(changedTasks)-show)))
			break
		}
		lines = append(lines, m.taskLines(t, roleW, width)...)
	}
	for _, t := range failedTasks {
		lines = append(lines, m.taskLines(t, roleW, width)...)
	}
	if r.err != nil && failed == 0 {
		for _, l := range r.tail {
			lines = append(lines, "     "+sFaint.Render(truncate(l, width-6)))
		}
	}
	return lines
}

func (m model) footer(width int) []string {
	if !m.done {
		if m.aborted {
			return []string{sFailed.Render(" aborting…")}
		}
		return []string{sFaint.Render(" ctrl+c abort")}
	}
	var out []string
	for _, n := range m.res.Notes {
		out = append(out, " "+sNote.Render("→ "+n))
	}
	if len(out) > 0 {
		out = append(out, "")
	}

	var box string
	res := m.res
	switch {
	case m.aborted:
		box = sBox.BorderForeground(cRed).Render(sFailed.Bold(true).Render("ABORTED"))
	case res.Err == nil && res.Once:
		box = sBox.BorderForeground(cGreen).Render(sOK.Bold(true).Render("APPLIED ✓") + sDim.Render("   idempotency check skipped (--once)"))
	case res.Err == nil:
		box = sBox.BorderForeground(cGreen).Render(sOK.Bold(true).Render("IDEMPOTENT ✓") + sDim.Render("   second run: changed=0 · total "+dur(m.finished.Sub(m.started))))
	case errors.Is(res.Err, app.ErrNotIdempotent):
		box = sBox.BorderForeground(cRed).Render(sFailed.Bold(true).Render("NOT IDEMPOTENT ✗") +
			sDim.Render(fmt.Sprintf("   second run changed %d task(s)", len(res.Changed))))
	default:
		msg := lipgloss.NewStyle().Width(max(width-20, 30)).Render(res.Err.Error())
		box = sBox.BorderForeground(cRed).Render(sFailed.Bold(true).Render("FAILED ✗") + "\n" + sDim.Render(msg) +
			"\n" + sFaint.Render("re-run with --plain for full Ansible output"))
	}
	for _, l := range strings.Split(box, "\n") {
		out = append(out, " "+l)
	}
	if m.installErr != nil {
		wrap := lipgloss.NewStyle().Width(max(width-4, 20))
		for _, l := range m.installTail {
			for _, w := range strings.Split(wrap.Render(l), "\n") {
				out = append(out, "   "+sFaint.Render(strings.TrimRight(w, " ")))
			}
		}
	}

	if len(m.runs) > 0 {
		for _, rc := range m.runs[len(m.runs)-1].state.Recaps {
			out = append(out, sFaint.Render(fmt.Sprintf("  %s  ok=%d changed=%d unreachable=%d failed=%d skipped=%d",
				rc.Host, rc.OK, rc.Changed, rc.Unreachable, rc.Failed, rc.Skipped)))
		}
	}
	return append(out, "")
}

// ---------------------------------------------------------------- helpers

func roleWidth(tasks []*runner.Task) int {
	w := 0
	for _, t := range tasks {
		w = max(w, len(t.Role))
	}
	return w
}

func orWaiting(s, spin string) string {
	if s == "" {
		return spin
	}
	return s
}

func dur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if n < 1 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func lineCount(lines []string) int {
	n := 0
	for _, l := range lines {
		n += strings.Count(l, "\n") + 1
	}
	return n
}

func join(parts ...[]string) string {
	var all []string
	for _, p := range parts {
		all = append(all, p...)
	}
	return strings.Join(all, "\n")
}
