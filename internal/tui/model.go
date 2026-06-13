package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/anerdwithaknife/gh-app/internal/github"
	"github.com/anerdwithaknife/gh-app/internal/store"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type viewState int

const (
	stateList viewState = iota
	stateForm
	stateConfirmDelete
	stateActions // action menu for the selected app
	stateInstallations
	stateResult // generic text result (JWT, access token, OAuth tokens)
	stateOAuthForm
	stateOAuthWaiting // browser opened, waiting for callback
)

// ── Internal messages ─────────────────────────────────────────────────────────

type appsLoadedMsg struct {
	apps []*store.App
	err  error
}

type appSavedMsg struct{ err error }
type appDeletedMsg struct{ err error }

type clipboardMsg struct{ err error }

// ── Model ─────────────────────────────────────────────────────────────────────

type model struct {
	db    store.StoreInterface
	state viewState

	// list state
	apps   []*store.App
	cursor int

	// forms
	form      *appForm
	oauthForm *oauthPortForm

	// feedback
	status  string
	errMsg  string
	copied  string // transient clipboard confirmation
	loading bool   // true while waiting for an async action result

	// animation
	spinner spinner.Model

	// window
	width  int
	height int

	// action context (set when entering stateActions)
	selectedApp   *store.App
	installations []github.AppInstallation
	installCursor int
	resultTitle   string
	result        string // primary value to display / copy
	resultExtra   string // secondary value (refresh token for OAuth)
	oauthURL      string // shown while waiting for OAuth callback
	oauthCancel   context.CancelFunc
}

func newModel(db store.StoreInterface) model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = statusStyle
	return model{db: db, spinner: s}
}

func loadApps(db store.StoreInterface) tea.Cmd {
	return func() tea.Msg {
		apps, err := db.GetAllApps()
		return appsLoadedMsg{apps: apps, err: err}
	}
}

func copyToClipboard(s string) tea.Cmd {
	return func() tea.Msg {
		return clipboardMsg{err: clipboard.WriteAll(s)}
	}
}

func (m model) Init() tea.Cmd {
	return loadApps(m.db)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Global quit shortcut.
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "q":
			// Don't quit when user is typing in a form.
			if m.state != stateForm && m.state != stateOAuthForm {
				return m, tea.Quit
			}
		}
	}

	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		// Keep ticking only while spinner is visible.
		if m.loading || m.state == stateOAuthWaiting {
			return m, cmd
		}
		return m, nil

	case clipboardMsg:
		if msg.err != nil {
			m.copied = "✗ clipboard error: " + msg.err.Error()
		} else {
			m.copied = "✓ copied!"
		}
		return m, nil

	// ── App list ──────────────────────────────────────────────────────────────

	case appsLoadedMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.apps = msg.apps
		if m.cursor >= len(m.apps) && m.cursor > 0 {
			m.cursor = len(m.apps) - 1
		}
		return m, nil

	case formDoneMsg:
		if msg.err != nil {
			m.state = stateList
			m.errMsg = msg.err.Error()
			return m, loadApps(m.db)
		}
		return m, m.saveApp(msg.app)

	case formCancelMsg:
		m.state = stateList
		return m, nil

	case appSavedMsg:
		m.state = stateList
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.status = "App saved."
			m.errMsg = ""
		}
		return m, loadApps(m.db)

	case appDeletedMsg:
		m.state = stateList
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.status = "App deleted."
			m.errMsg = ""
		}
		return m, loadApps(m.db)

	// ── Action results ────────────────────────────────────────────────────────

	case jwtResultMsg:
		m.loading = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.state = stateActions
			return m, nil
		}
		m.resultTitle = "JWT Token"
		m.result = msg.token
		m.resultExtra = ""
		m.copied = ""
		m.state = stateResult
		return m, nil

	case installationsResultMsg:
		m.loading = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.state = stateActions
			return m, nil
		}
		m.installations = msg.installations
		m.installCursor = 0
		m.copied = ""
		m.state = stateInstallations
		return m, nil

	case accessTokenResultMsg:
		m.loading = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.state = stateInstallations
			return m, nil
		}
		m.resultTitle = "Access Token"
		m.result = msg.token
		m.resultExtra = ""
		m.copied = ""
		m.state = stateResult
		return m, nil

	case oauthResultMsg:
		if msg.err != nil {
			if m.state != stateOAuthWaiting {
				return m, nil
			}
			m.errMsg = msg.err.Error()
			m.state = stateActions
			return m, nil
		}
		m.resultTitle = "OAuth Tokens"
		m.result = msg.accessToken
		m.resultExtra = msg.refreshToken
		m.copied = ""
		m.state = stateResult
		return m, nil

	// ── OAuth port form results ───────────────────────────────────────────────

	case oauthPortFormDoneMsg:
		port, err := strconv.Atoi(strings.TrimSpace(msg.portStr))
		if err != nil || port < 1 || port > 65535 {
			m.errMsg = "invalid port number"
			m.state = stateActions
			return m, nil
		}
		m.oauthURL = oauthAuthURL(m.selectedApp.ClientID, port)
		ctx, cancel := context.WithCancel(context.Background())
		m.oauthCancel = cancel
		m.state = stateOAuthWaiting
		return m, tea.Batch(cmdRunOAuth(ctx, m.selectedApp, port), m.spinner.Tick)

	case oauthPortFormCancelMsg:
		m.state = stateActions
		return m, nil
	}

	// ── State-specific key handling ───────────────────────────────────────────

	switch m.state {
	case stateList:
		if k, ok := msg.(tea.KeyMsg); ok {
			return m.updateList(k)
		}
	case stateConfirmDelete:
		if k, ok := msg.(tea.KeyMsg); ok {
			return m.updateConfirmDelete(k)
		}
	case stateForm:
		return m.updateAppForm(msg)
	case stateActions:
		if k, ok := msg.(tea.KeyMsg); ok {
			return m.updateActions(k)
		}
	case stateInstallations:
		if k, ok := msg.(tea.KeyMsg); ok {
			return m.updateInstallations(k)
		}
	case stateResult:
		if k, ok := msg.(tea.KeyMsg); ok {
			return m.updateResult(k)
		}
	case stateOAuthWaiting:
		if k, ok := msg.(tea.KeyMsg); ok && k.String() == "esc" {
			if m.oauthCancel != nil {
				m.oauthCancel()
				m.oauthCancel = nil
			}
			m.state = stateActions
			return m, nil
		}
		return m, nil
	case stateOAuthForm:
		return m.updateOAuthForm(msg)
	}

	return m, nil
}

// ── State updaters ────────────────────────────────────────────────────────────

func (m model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	m.errMsg = ""

	switch msg.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.apps)-1 {
			m.cursor++
		}
	case "a":
		m.state = stateForm
		m.form = newAddForm()
		return m, m.form.Init()
	case "e":
		if len(m.apps) == 0 {
			return m, nil
		}
		m.state = stateForm
		m.form = newEditForm(m.apps[m.cursor])
		return m, m.form.Init()
	case "d":
		if len(m.apps) == 0 {
			return m, nil
		}
		m.state = stateConfirmDelete
	case "enter":
		if len(m.apps) == 0 {
			return m, nil
		}
		m.selectedApp = m.apps[m.cursor]
		m.errMsg = ""
		m.loading = false
		m.state = stateActions
	}
	return m, nil
}

func (m model) updateConfirmDelete(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		return m, m.deleteApp(m.apps[m.cursor].Slug)
	case "n", "N", "esc":
		m.state = stateList
		m.status = "Deletion cancelled."
	}
	return m, nil
}

func (m model) updateAppForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.form == nil {
		m.state = stateList
		return m, nil
	}
	updated, cmd := m.form.Update(msg)
	if f, ok := updated.(*appForm); ok {
		m.form = f
	}
	return m, cmd
}

func (m model) updateActions(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.loading {
		return m, nil
	}
	m.errMsg = ""
	m.copied = ""

	switch msg.String() {
	case "esc":
		m.state = stateList
	case "j":
		m.loading = true
		return m, tea.Batch(cmdGenerateJWT(m.selectedApp), m.spinner.Tick)
	case "i":
		m.loading = true
		return m, tea.Batch(cmdFetchInstallations(m.selectedApp), m.spinner.Tick)

	case "o":
		m.oauthForm = newOAuthPortForm()
		m.state = stateOAuthForm
		return m, m.oauthForm.Init()
	}
	return m, nil
}

func (m model) updateInstallations(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.state = stateActions
		m.errMsg = ""
	case "up", "k":
		if m.installCursor > 0 {
			m.installCursor--
		}
	case "down", "j":
		if m.installCursor < len(m.installations)-1 {
			m.installCursor++
		}
	case "c":
		if len(m.installations) > 0 {
			id := fmt.Sprintf("%d", m.installations[m.installCursor].Id)
			return m, copyToClipboard(id)
		}
	case "enter":
		if len(m.installations) > 0 {
			installID := fmt.Sprintf("%d", m.installations[m.installCursor].Id)
			m.loading = true
			return m, tea.Batch(cmdGenerateToken(m.selectedApp, installID, ""), m.spinner.Tick)
		}
	}
	return m, nil
}

func (m model) updateResult(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "enter", "backspace":
		backState := stateActions
		if m.resultTitle == "Access Token" {
			backState = stateInstallations
		}
		m.result = ""
		m.resultExtra = ""
		m.resultTitle = ""
		m.errMsg = ""
		m.copied = ""
		m.state = backState
	case "c":
		if m.result != "" {
			return m, copyToClipboard(m.result)
		}
	case "r":
		if m.resultExtra != "" {
			return m, copyToClipboard(m.resultExtra)
		}
	}
	return m, nil
}

func (m model) updateOAuthForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.oauthForm == nil {
		m.state = stateActions
		return m, nil
	}
	updated, cmd := m.oauthForm.Update(msg)
	if f, ok := updated.(*oauthPortForm); ok {
		m.oauthForm = f
	}
	return m, cmd
}

// ── Store helpers ─────────────────────────────────────────────────────────────

func (m model) saveApp(app *store.App) tea.Cmd {
	return func() tea.Msg {
		return appSavedMsg{err: m.db.SaveApp(app)}
	}
}

func (m model) deleteApp(slug string) tea.Cmd {
	return func() tea.Msg {
		return appDeletedMsg{err: m.db.DeleteApp(slug)}
	}
}

// ── Views ─────────────────────────────────────────────────────────────────────

func (m model) View() string {
	switch m.state {
	case stateForm:
		if m.form != nil {
			return m.form.View()
		}
	case stateOAuthForm:
		if m.oauthForm != nil {
			return m.oauthForm.View()
		}
	case stateConfirmDelete:
		return m.viewConfirmDelete()
	case stateActions:
		return m.viewActions()
	case stateInstallations:
		return m.viewInstallations()
	case stateResult:
		return m.viewResult()
	case stateOAuthWaiting:
		return m.viewOAuthWaiting()
	}
	return m.viewList()
}

func renderHeader(title string) string {
	return titleStyle.Render(title) + "\n" +
		dividerStyle.Render(strings.Repeat("─", 40)) + "\n"
}

func (m model) viewList() string {
	var sb strings.Builder
	sb.WriteString(renderHeader("󰊤  gh-app"))

	if len(m.apps) == 0 {
		sb.WriteString(dimItemStyle.Render("No apps saved. Press [a] to add one."))
		sb.WriteString("\n")
	} else {
		for i, app := range m.apps {
			detail := appDetailStyle.Render(fmt.Sprintf("id:%d", app.AppID))
			line := fmt.Sprintf("%-20s  %s", app.Slug, detail)
			if i == m.cursor {
				sb.WriteString(selectedItemStyle.Render(line))
			} else {
				sb.WriteString(appItemStyle.Render(line))
			}
			sb.WriteString("\n")
		}
	}

	if m.status != "" {
		sb.WriteString(statusStyle.Render("\n✓ " + m.status))
		sb.WriteString("\n")
	}
	if m.errMsg != "" {
		sb.WriteString(errorStyle.Render("\n✗ " + m.errMsg))
		sb.WriteString("\n")
	}

	sb.WriteString(helpStyle.Render("[↑/↓] navigate  [↵] actions  [a] add  [e] edit  [d] delete  [q] quit"))
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

func (m model) viewConfirmDelete() string {
	if len(m.apps) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(renderHeader("󰊤  gh-app"))
	sb.WriteString("\n")
	sb.WriteString(confirmStyle.Render(fmt.Sprintf("Delete app %q? [y/n]", m.apps[m.cursor].Slug)))
	sb.WriteString("\n")
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

func (m model) viewActions() string {
	if m.selectedApp == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(renderHeader(fmt.Sprintf("󰊤  %s", m.selectedApp.Slug)))
	sb.WriteString(appDetailStyle.Render(
		fmt.Sprintf("App ID: %d  |  Client ID: %s", m.selectedApp.AppID, m.selectedApp.ClientID),
	))
	sb.WriteString("\n\n")

	if m.loading {
		sb.WriteString(m.spinner.View())
		sb.WriteString(statusStyle.Render("  Loading…"))
		sb.WriteString("\n")
	} else {
		sb.WriteString(appItemStyle.Render("[j]  Generate JWT"))
		sb.WriteString("\n")
		sb.WriteString(appItemStyle.Render("[i]  List installations"))
		sb.WriteString("\n")

		sb.WriteString(appItemStyle.Render("[o]  OAuth flow"))
		sb.WriteString("\n")
		if m.errMsg != "" {
			sb.WriteString(errorStyle.Render("\n✗ " + m.errMsg))
			sb.WriteString("\n")
		}
		sb.WriteString(helpStyle.Render("\n[esc] back to app list"))
	}
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

func (m model) viewInstallations() string {
	appName := ""
	if m.selectedApp != nil {
		appName = m.selectedApp.Slug
	}
	var sb strings.Builder
	sb.WriteString(renderHeader(fmt.Sprintf("󰊤  Installations — %s", appName)))
	sb.WriteString("\n")

	if len(m.installations) == 0 {
		sb.WriteString(dimItemStyle.Render("No installations found."))
		sb.WriteString("\n")
	} else {
		sb.WriteString(appDetailStyle.Render(fmt.Sprintf("%-15s  %-22s  %s", "ID", "Account", "Type")))
		sb.WriteString("\n")
		sb.WriteString(dividerStyle.Render(strings.Repeat("─", 50)))
		sb.WriteString("\n")
		for i, inst := range m.installations {
			row := fmt.Sprintf("%-15d  %-22s  %s", inst.Id, inst.Account.Login, inst.TargetType)
			if i == m.installCursor {
				sb.WriteString(selectedItemStyle.Render(row))
			} else {
				sb.WriteString(appItemStyle.Render(row))
			}
			sb.WriteString("\n")
		}
		if m.copied != "" {
			sb.WriteString(statusStyle.Render("\n" + m.copied))
			sb.WriteString("\n")
		}
		sb.WriteString(helpStyle.Render("\n[↑/↓] navigate  [↵] generate token  [c] copy ID  [esc] back"))
	}

	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

func (m model) viewResult() string {
	var sb strings.Builder
	sb.WriteString(renderHeader(fmt.Sprintf("󰊤  %s", m.resultTitle)))
	sb.WriteString("\n")

	if m.resultExtra != "" {
		// OAuth: show both tokens labeled.
		sb.WriteString(appDetailStyle.Render("Access Token:"))
		sb.WriteString("\n")
		sb.WriteString(m.result)
		sb.WriteString("\n\n")
		sb.WriteString(appDetailStyle.Render("Refresh Token:"))
		sb.WriteString("\n")
		sb.WriteString(m.resultExtra)
		sb.WriteString("\n")
	} else {
		sb.WriteString(m.result)
		sb.WriteString("\n")
	}

	if m.copied != "" {
		sb.WriteString(statusStyle.Render("\n" + m.copied))
		sb.WriteString("\n")
	}

	copyHint := "[c] copy"
	if m.resultExtra != "" {
		copyHint = "[c] copy access token  [r] copy refresh token"
	}
	sb.WriteString(helpStyle.Render("\n" + copyHint + "  [esc] back to actions"))
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

func (m model) viewOAuthWaiting() string {
	appName := ""
	if m.selectedApp != nil {
		appName = m.selectedApp.Slug
	}
	var sb strings.Builder
	sb.WriteString(renderHeader(fmt.Sprintf("󰊤  OAuth — %s", appName)))
	sb.WriteString("\n")
	sb.WriteString(m.spinner.View())
	sb.WriteString(statusStyle.Render("  Waiting for browser authorization…"))
	sb.WriteString("\n\n")
	sb.WriteString(appDetailStyle.Render("If your browser didn't open, visit:"))
	sb.WriteString("\n")

	border := strings.Repeat("─", len(m.oauthURL)+2)
	sb.WriteString(fmt.Sprintf("┌%s┐\n│ %s │\n└%s┘", border, m.oauthURL, border))
	sb.WriteString("\n\n")
	sb.WriteString(dimItemStyle.Render("Waiting… (times out after 5 minutes)"))
	sb.WriteString("\n")
	sb.WriteString(helpStyle.Render("[esc] cancel"))
	sb.WriteString("\n")
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

// Start launches the TUI.
func Start() error {
	db, err := store.NewDefaultStore(true)
	if err != nil {
		return fmt.Errorf("loading store: %w", err)
	}
	defer db.Close()

	p := tea.NewProgram(newModel(db), tea.WithAltScreen())
	_, err = p.Run()
	return err
}
