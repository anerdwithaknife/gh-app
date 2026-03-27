# gh-app Copilot Instructions

## Project Overview

`gh-app` is a [GitHub CLI extension](https://cli.github.com/manual/gh_extension) for managing GitHub Apps — saving credentials, generating JWTs, listing installations, and generating access tokens via OAuth or installation tokens.

## Build & Test

```bash
go build ./...          # build
go vet ./...            # lint
go test ./...           # run all tests (none exist yet)
go test ./internal/...  # test a specific package
```

Releases are triggered by pushing a `v*` tag; the `cli/gh-extension-precompile` action cross-compiles and publishes the extension.

## Architecture

```
main.go                    → calls cmd.Execute()
cmd/
  root.go                  → defines rootCmd; RunE launches tui.Start() when no subcommand given
  save.go, jwt.go, token.go, installations.go, oauth.go, list.go
internal/
  github/
    client.go              → GitHubClient with Get/Post methods
    calls.go               → GitHub API functions (GetAppDetails, GetAppInstallations, GenerateAccessToken)
    generate-jwt.go        → GenerateGithubAppJWT (RS256, 10-min expiry)
    responses.go           → API response structs (AppDetails, AppInstallation, AppToken)
  store/
    store.go               → StoreInterface + NewDefaultStore factory
    store_yaml.go          → yamlStore implementation (mutex-protected, persists to YAML)
  tui/
    styles.go              → Lip Gloss style definitions
    model.go               → Bubble Tea root model; states: stateList, stateForm, stateConfirmDelete
    form.go                → Huh form for add/edit (wraps huh.Form, handles save/cancel)
```

**Entry point:** `gh app` (no subcommand) → `rootCmd.RunE` → `tui.Start()`

**Data flow for most commands:**
1. Load app from YAML store by slug → 2. Generate JWT from stored private key → 3. Call GitHub API using the JWT → 4. Output result

**Authentication split:**
- `GetAppDetails` (used during `save` and TUI add without app ID) uses `GH_TOKEN` env var
- All other API calls use a short-lived JWT generated from the stored private key

## Key Conventions

### Adding a new subcommand
1. Create `cmd/<name>.go` with a `var <name>Cmd = &cobra.Command{...}`
2. Register it in `init()` with `rootCmd.AddCommand(<name>Cmd)`
3. Load the store with `store.NewDefaultStore(false)` (read-only) or `true` (creates if missing, e.g. `save`)

### TUI architecture
- `model.go` contains the Bubble Tea model; the `viewState` enum drives which view is rendered
- Forms are wrapped in `appForm` (form.go); they emit `formDoneMsg` or `formCancelMsg` back to the root model
- `formDoneMsg` carries the resolved `*store.App` ready to persist — private key resolution and GitHub API fetch happen inside `appForm.save()`
- All store interactions go through `StoreInterface` — no direct YAML coupling in the TUI layer

### Store usage
- Default path: `~/.gh-app.yaml`; override with `GH_APP_STORE_PATH` (must include filename)
- `NewDefaultStore(createIfMissing bool)`: pass `true` only when the command intentionally creates new entries
- `StoreInterface` is defined to allow future backends beyond YAML

### Table output (non-TUI commands)
Use `rodaine/table` with `fatih/color` for colored tabular output — see `cmd/installations.go` or `cmd/oauth.go` for the pattern (green underline header, yellow first column).

### Error handling
Commands use `log.Fatalf` for unrecoverable errors and `cmd.Println` / `log.Println` for user-facing messages. `fmt.Println` is used for plain output like tokens that may be piped.
