package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/anerdwithaknife/gh-app/internal/github"
	"github.com/anerdwithaknife/gh-app/internal/store"
	tea "github.com/charmbracelet/bubbletea"
)

// Result message types for app actions.

type jwtResultMsg struct {
	token string
	err   error
}

type installationsResultMsg struct {
	installations []github.AppInstallation
	err           error
}

type accessTokenResultMsg struct {
	token string
	err   error
}

type oauthResultMsg struct {
	accessToken  string
	refreshToken string
	err          error
}

// oauthCallbackRoute is the fixed OAuth callback path.
const oauthCallbackRoute = "/api/auth/callback/github"

// oauthAuthURL computes the GitHub OAuth authorization URL for a given port.
func oauthAuthURL(clientID string, port int) string {
	redirectURL := fmt.Sprintf("http://localhost:%d%s", port, oauthCallbackRoute)
	return fmt.Sprintf(
		"https://github.com/login/oauth/authorize?client_id=%s&redirect_uri=%s",
		clientID, redirectURL,
	)
}

func cmdGenerateJWT(app *store.App) tea.Cmd {
	return func() tea.Msg {
		token, err := github.GenerateGithubAppJWT(app.AppID, app.PrivateKey)
		return jwtResultMsg{token: token, err: err}
	}
}

func cmdFetchInstallations(app *store.App) tea.Cmd {
	return func() tea.Msg {
		jwtToken, err := github.GenerateGithubAppJWT(app.AppID, app.PrivateKey)
		if err != nil {
			return installationsResultMsg{err: fmt.Errorf("generating JWT: %w", err)}
		}
		insts, err := github.GetAppInstallations(jwtToken, app.AppID)
		return installationsResultMsg{installations: insts, err: err}
	}
}

func cmdGenerateToken(app *store.App, installationID, orgName string) tea.Cmd {
	return func() tea.Msg {
		jwtToken, err := github.GenerateGithubAppJWT(app.AppID, app.PrivateKey)
		if err != nil {
			return accessTokenResultMsg{err: fmt.Errorf("generating JWT: %w", err)}
		}
		if installationID == "" {
			insts, err := github.GetAppInstallations(jwtToken, app.AppID)
			if err != nil {
				return accessTokenResultMsg{err: fmt.Errorf("fetching installations: %w", err)}
			}
			for _, inst := range insts {
				if inst.Account.Login == orgName {
					installationID = fmt.Sprintf("%d", inst.Id)
					break
				}
			}
			if installationID == "" {
				return accessTokenResultMsg{err: fmt.Errorf("no installation found for org: %s", orgName)}
			}
		}
		token, err := github.GenerateAccessToken(jwtToken, app.AppID, installationID)
		return accessTokenResultMsg{token: token, err: err}
	}
}

// cmdRunOAuth starts the local OAuth callback server, opens the browser, and
// waits for the authorization callback (5-minute timeout).
func cmdRunOAuth(ctx context.Context, app *store.App, port int) tea.Cmd {
	return func() tea.Msg {
		resultChan := make(chan oauthResultMsg, 1)

		mux := http.NewServeMux()
		srv := &http.Server{
			Addr:    fmt.Sprintf(":%d", port),
			Handler: mux,
		}

		mux.HandleFunc(oauthCallbackRoute, func(w http.ResponseWriter, r *http.Request) {
			code := r.URL.Query().Get("code")
			if code == "" {
				http.Error(w, "code parameter missing", http.StatusBadRequest)
				sendOnce(resultChan, oauthResultMsg{err: fmt.Errorf("OAuth callback missing 'code' parameter")})
				return
			}

			params := url.Values{}
			params.Add("client_id", app.ClientID)
			params.Add("client_secret", app.ClientSecret)
			params.Add("code", code)

			req, err := http.NewRequest("POST", "https://github.com/login/oauth/access_token", nil)
			if err != nil {
				sendOnce(resultChan, oauthResultMsg{err: fmt.Errorf("creating token request: %w", err)})
				return
			}
			req.URL.RawQuery = params.Encode()
			req.Header.Set("Accept", "application/json")

			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				http.Error(w, "token exchange failed", http.StatusInternalServerError)
				sendOnce(resultChan, oauthResultMsg{err: fmt.Errorf("exchanging code: %w", err)})
				return
			}
			defer resp.Body.Close()

			var tokenData struct {
				AccessToken  string `json:"access_token"`
				RefreshToken string `json:"refresh_token"`
				Error        string `json:"error"`
				ErrorDesc    string `json:"error_description"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&tokenData); err != nil {
				sendOnce(resultChan, oauthResultMsg{err: fmt.Errorf("decoding response: %w", err)})
				return
			}
			if tokenData.Error != "" {
				sendOnce(resultChan, oauthResultMsg{err: fmt.Errorf("%s: %s", tokenData.Error, tokenData.ErrorDesc)})
				return
			}

			fmt.Fprintln(w, "Authorization successful! You can close this tab.")
			sendOnce(resultChan, oauthResultMsg{
				accessToken:  tokenData.AccessToken,
				refreshToken: tokenData.RefreshToken,
			})
		})

		go func() {
			if err := srv.ListenAndServe(); err != http.ErrServerClosed {
				sendOnce(resultChan, oauthResultMsg{err: fmt.Errorf("starting OAuth server: %w", err)})
			}
		}()

		// Wait for the server to be ready before opening the browser.
		time.Sleep(100 * time.Millisecond)
		openBrowserURL(oauthAuthURL(app.ClientID, port))

		select {
		case result := <-resultChan:
			shutdownServer(srv)
			return result
		case <-ctx.Done():
			shutdownServer(srv)
			return oauthResultMsg{err: fmt.Errorf("cancelled")}
		case <-time.After(5 * time.Minute):
			shutdownServer(srv)
			return oauthResultMsg{err: fmt.Errorf("timed out waiting for OAuth callback")}
		}
	}
}

func sendOnce(ch chan<- oauthResultMsg, msg oauthResultMsg) {
	select {
	case ch <- msg:
	default:
	}
}

func shutdownServer(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(ctx) //nolint:errcheck
}

func openBrowserURL(rawURL string) {
	var cmd string
	var args []string

	browser := os.Getenv("BROWSER")
	if browser != "" {
		cmd = browser
	} else {
		switch runtime.GOOS {
		case "windows":
			cmd = "cmd"
			args = []string{"/c", "start"}
		case "darwin":
			cmd = "open"
		default:
			cmd = "xdg-open"
		}
	}
	args = append(args, rawURL)
	exec.Command(cmd, args...).Start() //nolint:errcheck
}
