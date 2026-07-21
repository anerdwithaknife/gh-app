package github

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// resolveToken returns a GitHub token for app-metadata lookups.
//
// It prefers the GH_TOKEN / GITHUB_TOKEN environment variables, then falls back
// to `gh auth token`, which resolves the credential from gh's own store
// (including the OS keyring). This makes the lookup work whether the user
// exported a token or authenticated with `gh auth login`: gh does not inject
// GH_TOKEN into an extension's environment.
func resolveToken() (string, error) {
	if t := strings.TrimSpace(os.Getenv("GH_TOKEN")); t != "" {
		return t, nil
	}
	if t := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); t != "" {
		return t, nil
	}
	if out, err := exec.Command("gh", "auth", "token").Output(); err == nil {
		if t := strings.TrimSpace(string(out)); t != "" {
			return t, nil
		}
	}
	return "", fmt.Errorf("no GitHub token found: run `gh auth login` or set GH_TOKEN")
}

func GetAppDetails(slug string) (*AppDetails, error) {
	ctx := context.Background()
	token, err := resolveToken()
	if err != nil {
		return nil, err
	}
	client := NewGitHubClient(token)

	var appDetails AppDetails
	if err := client.Get(ctx, fmt.Sprintf("apps/%s", slug), &appDetails); err != nil {
		return nil, err
	}

	return &appDetails, nil
}

func GetPrivateKey(privateKeyFile string) (string, error) {
	if privateKeyFile == "" {
		return "", fmt.Errorf("path to private key file must not be empty")
	}
	privateKey, err := os.ReadFile(privateKeyFile)
	if err != nil {
		return "", fmt.Errorf("error reading private key file: %w", err)
	}
	return string(privateKey), nil
}

func GetAppInstallations(jwtToken string, appId int) ([]AppInstallation, error) {
	ctx := context.Background()
	client := NewGitHubClient(jwtToken)

	var appInstallations []AppInstallation
	if err := client.Get(ctx, "app/installations", &appInstallations); err != nil {
		return nil, fmt.Errorf("error fetching app installations: %w", err)
	}

	return appInstallations, nil
}

func GenerateAccessToken(jwtToken string, appId int, installationId string) (string, error) {
	ctx := context.Background()
	client := NewGitHubClient(jwtToken)

	var appToken AppToken
	if err := client.Post(ctx, fmt.Sprintf("app/installations/%s/access_tokens", installationId), &appToken); err != nil {
		return "", fmt.Errorf("error generating app token: %w", err)
	}

	return appToken.Token, nil
}
