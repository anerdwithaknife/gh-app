package tui

import (
	"fmt"
	"strings"

	"github.com/anerdwithaknife/gh-app/internal/github"
	"github.com/anerdwithaknife/gh-app/internal/store"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
)

type formMode int

const (
	formModeAdd formMode = iota
	formModeEdit
)

type formDoneMsg struct {
	app *store.App
	err error
}

type formCancelMsg struct{}

// appForm wraps a huh.Form for adding or editing an app.
type appForm struct {
	mode       formMode
	form       *huh.Form
	slug       string
	appIDStr   string
	privateKey string
	clientID   string
	clientSecret string
}

func newAddForm() *appForm {
	f := &appForm{mode: formModeAdd}
	f.form = f.build()
	return f
}

func newEditForm(app *store.App) *appForm {
	f := &appForm{
		mode:         formModeEdit,
		slug:         app.Slug,
		appIDStr:     fmt.Sprintf("%d", app.AppID),
		privateKey:   app.PrivateKey,
		clientID:     app.ClientID,
		clientSecret: app.ClientSecret,
	}
	f.form = f.build()
	return f
}

func (f *appForm) build() *huh.Form {
	slugNote := "Used to look up the app in the local store and on GitHub."
	appIDNote := "Leave blank to fetch app details from GitHub using GH_TOKEN."
	keyNote := "Paste the full PEM content of the private key, or a file path (e.g. ~/app.pem)."

	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("App Slug").
				Description(slugNote).
				Value(&f.slug).
				Validate(func(s string) error {
					if strings.TrimSpace(s) == "" {
						return fmt.Errorf("slug is required")
					}
					return nil
				}),

			huh.NewInput().
				Title("App ID").
				Description(appIDNote).
				Value(&f.appIDStr),

			huh.NewInput().
				Title("Client ID").
				Value(&f.clientID),

			huh.NewInput().
				Title("Client Secret").
				EchoMode(huh.EchoModePassword).
				Value(&f.clientSecret),
		),
		huh.NewGroup(
			huh.NewText().
				Title("Private Key (PEM or file path)").
				Description(keyNote).
				Value(&f.privateKey).
				Validate(func(s string) error {
					if strings.TrimSpace(s) == "" {
						return fmt.Errorf("private key is required")
					}
					return nil
				}),
		),
	)
}

func (f *appForm) Init() tea.Cmd {
	return f.form.Init()
}

func (f *appForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		if msg.String() == "esc" {
			return f, func() tea.Msg { return formCancelMsg{} }
		}
	}

	form, cmd := f.form.Update(msg)
	if hf, ok := form.(*huh.Form); ok {
		f.form = hf
	}

	if f.form.State == huh.StateCompleted {
		return f, f.save()
	}

	if f.form.State == huh.StateAborted {
		return f, func() tea.Msg { return formCancelMsg{} }
	}

	return f, cmd
}

func (f *appForm) save() tea.Cmd {
	return func() tea.Msg {
		slug := strings.TrimSpace(f.slug)
		keyInput := strings.TrimSpace(f.privateKey)

		var privateKey string
		var appID int
		var appName string
		var clientID string

		// Resolve private key: file path or inline PEM
		if !strings.Contains(keyInput, "-----BEGIN") {
			pk, err := github.GetPrivateKey(keyInput)
			if err != nil {
				return formDoneMsg{err: fmt.Errorf("reading private key: %w", err)}
			}
			privateKey = pk
		} else {
			privateKey = keyInput
		}

		// Parse app ID
		if strings.TrimSpace(f.appIDStr) != "" {
			if _, err := fmt.Sscanf(f.appIDStr, "%d", &appID); err != nil {
				return formDoneMsg{err: fmt.Errorf("invalid app ID: %w", err)}
			}
			appName = slug
			clientID = strings.TrimSpace(f.clientID)
		} else {
			// Fetch from GitHub
			details, err := github.GetAppDetails(slug)
			if err != nil {
				return formDoneMsg{err: fmt.Errorf("fetching app details from GitHub: %w", err)}
			}
			appID = details.AppId
			appName = details.Name
			clientID = details.ClientId
		}

		if strings.TrimSpace(f.clientID) != "" {
			clientID = strings.TrimSpace(f.clientID)
		}

		app := &store.App{
			Slug:         slug,
			Name:         appName,
			AppID:        appID,
			ClientID:     clientID,
			ClientSecret: strings.TrimSpace(f.clientSecret),
			PrivateKey:   privateKey,
		}
		return formDoneMsg{app: app}
	}
}

func (f *appForm) View() string {
	return f.form.View()
}

// ── Token input form ─────────────────────────────────────────────────────────

type tokenFormDoneMsg struct {
	installationID string
	orgName        string
}

type tokenFormCancelMsg struct{}

type tokenInputForm struct {
	form           *huh.Form
	installationID string
	orgName        string
}

func newTokenInputForm() *tokenInputForm {
	f := &tokenInputForm{}
	f.form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Installation ID").
				Description("Leave blank to look up by org name instead.").
				Value(&f.installationID),
			huh.NewInput().
				Title("Org Name").
				Description("Leave blank if using an installation ID.").
				Value(&f.orgName).
				Validate(func(s string) error {
					if strings.TrimSpace(f.installationID) == "" && strings.TrimSpace(s) == "" {
						return fmt.Errorf("provide either an installation ID or an org name")
					}
					return nil
				}),
		),
	)
	return f
}

func (f *tokenInputForm) Init() tea.Cmd { return f.form.Init() }

func (f *tokenInputForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "esc" {
		return f, func() tea.Msg { return tokenFormCancelMsg{} }
	}
	form, cmd := f.form.Update(msg)
	if hf, ok := form.(*huh.Form); ok {
		f.form = hf
	}
	if f.form.State == huh.StateCompleted {
		id := strings.TrimSpace(f.installationID)
		org := strings.TrimSpace(f.orgName)
		return f, func() tea.Msg { return tokenFormDoneMsg{installationID: id, orgName: org} }
	}
	if f.form.State == huh.StateAborted {
		return f, func() tea.Msg { return tokenFormCancelMsg{} }
	}
	return f, cmd
}

func (f *tokenInputForm) View() string { return f.form.View() }

// ── OAuth port form ───────────────────────────────────────────────────────────

type oauthPortFormDoneMsg struct{ portStr string }
type oauthPortFormCancelMsg struct{}

type oauthPortForm struct {
	form    *huh.Form
	portStr string
}

func newOAuthPortForm() *oauthPortForm {
	f := &oauthPortForm{portStr: "3000"}
	f.form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Callback Port").
				Description("Local port for the OAuth callback server (default: 3000).").
				Value(&f.portStr).
				Validate(func(s string) error {
					var p int
					if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &p); err != nil || p < 1 || p > 65535 {
						return fmt.Errorf("must be a valid port number (1–65535)")
					}
					return nil
				}),
		),
	)
	return f
}

func (f *oauthPortForm) Init() tea.Cmd { return f.form.Init() }

func (f *oauthPortForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "esc" {
		return f, func() tea.Msg { return oauthPortFormCancelMsg{} }
	}
	form, cmd := f.form.Update(msg)
	if hf, ok := form.(*huh.Form); ok {
		f.form = hf
	}
	if f.form.State == huh.StateCompleted {
		portStr := f.portStr
		return f, func() tea.Msg { return oauthPortFormDoneMsg{portStr: portStr} }
	}
	if f.form.State == huh.StateAborted {
		return f, func() tea.Msg { return oauthPortFormCancelMsg{} }
	}
	return f, cmd
}

func (f *oauthPortForm) View() string { return f.form.View() }
