package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	repoRoot  = "../.."
	pluginDir = repoRoot + "/plugins/consigne"
)

// TestMain lets the test binary stand in for the installed command: installed
// copies are scripts that run it with this variable set.
func TestMain(m *testing.M) {
	if os.Getenv("CONSIGNE_TEST_AS_COMMAND") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// readJSON decodes a file, refusing fields that into doesn't have.
func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// shippedHooks returns the agents' session-start hooks, read from the plugin
// in the shape each agent documents. Claude Code and Codex share a file. A
// matcher would be an unknown field: the hook runs at every kind of start.
func shippedHooks(t *testing.T) map[string]hookHandler {
	t.Helper()
	var shared struct {
		Description string `json:"description"`
		Hooks       struct {
			SessionStart []struct {
				Hooks []hookHandler `json:"hooks"`
			}
		} `json:"hooks"`
	}
	readJSON(t, pluginDir+"/hooks/hooks.json", &shared)
	if s := shared.Hooks.SessionStart; len(s) != 1 || len(s[0].Hooks) != 1 {
		t.Fatalf("hooks/hooks.json has %+v, want one SessionStart hook", s)
	}

	// Antigravity: named hooks, with SessionStart handlers in a flat list.
	var antigravity map[string]struct{ SessionStart []hookHandler }
	readJSON(t, pluginDir+"/hooks.json", &antigravity)
	var flat []hookHandler
	for _, named := range antigravity {
		flat = append(flat, named.SessionStart...)
	}
	if len(flat) != 1 {
		t.Fatalf("hooks.json has %+v, want one SessionStart hook", flat)
	}

	return map[string]hookHandler{
		"claude and codex": shared.Hooks.SessionStart[0].Hooks[0],
		"antigravity":      flat[0],
	}
}

// install writes an executable consigne into dir.
func install(t *testing.T, dir, script string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "consigne"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// installReal installs a consigne that behaves as the real command.
func installReal(t *testing.T, dir string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	install(t, dir, `CONSIGNE_TEST_AS_COMMAND=1 exec "`+self+`" "$@"`)
}

// hookRun is one run of a shipped hook on a machine made of temporary folders.
type hookRun struct {
	root, home, path, state string
	env                     []string
}

func newHookRun(t *testing.T) *hookRun {
	t.Helper()
	root := t.TempDir()
	r := &hookRun{
		root:  root,
		home:  filepath.Join(root, "a home"),
		path:  filepath.Join(root, "on path"),
		state: filepath.Join(root, "the state"),
	}
	writeFiles(t, r.home, ".codex/AGENTS.md")
	r.env = []string{"HOME=" + r.home, "PATH=" + r.path, "XDG_STATE_HOME=" + r.state}
	return r
}

// systemFolder matches the fallbacks outside the home folder.
var systemFolder = regexp.MustCompile(` (/(?:opt|usr|home)/)`)

// run runs the hook as an agent does, and fails the test unless it is silent
// and successful (DEC-17). Folders outside the home are looked for under root,
// so that a consigne installed on this machine is never run.
func (r *hookRun) run(t *testing.T, hook hookHandler) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", systemFolder.ReplaceAllString(hook.Command, " "+r.root+"$1"))
	cmd.Env = r.env
	cmd.Dir = r.root
	cmd.Stdin = strings.NewReader(`{"hook_event_name":"SessionStart"}`)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("the hook failed: %v", err)
	}
	if len(out) > 0 {
		t.Errorf("the hook printed %q", out)
	}
}

func (r *hookRun) saved(t *testing.T) bool {
	t.Helper()
	if _, err := os.Stat(r.state); err != nil {
		return false
	}
	return slices.Equal(backedUp(t, r.state, r.home), []string{".codex/AGENTS.md"})
}

func forEachAgent(t *testing.T, test func(t *testing.T, hook hookHandler)) {
	for agent, hook := range shippedHooks(t) {
		t.Run(agent, func(t *testing.T) { test(t, hook) })
	}
}

func TestPluginHookSavesACopy(t *testing.T) {
	forEachAgent(t, func(t *testing.T, hook hookHandler) {
		r := newHookRun(t)
		installReal(t, r.path)
		r.run(t, hook)
		if !r.saved(t) {
			t.Error("no copy was saved")
		}
	})
}

// The folders of docs/design.md (Backups, The hook; DEC-21), in order.
func TestPluginHookFindsConsigneOutsidePath(t *testing.T) {
	forEachAgent(t, func(t *testing.T, hook hookHandler) {
		r := newHookRun(t)
		gobin, gopath := filepath.Join(r.root, "go bin"), filepath.Join(r.root, "go path")
		r.env = append(r.env, "GOBIN="+gobin, "GOPATH="+gopath+":/elsewhere")

		// Each folder in turn wins over all the later ones.
		folders := []string{
			r.path,
			gobin,
			filepath.Join(gopath, "bin"),
			filepath.Join(r.home, "go/bin"),
			filepath.Join(r.home, ".local/bin"),
			filepath.Join(r.root, "opt/homebrew/bin"),
			filepath.Join(r.root, "usr/local/bin"),
			filepath.Join(r.root, "home/linuxbrew/.linuxbrew/bin"),
		}
		log := filepath.Join(r.root, "log")
		for _, dir := range slices.Backward(folders) {
			install(t, dir, `echo "$0 $*" >"`+log+`"`)
			r.run(t, hook)
			got, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(dir, "consigne") + " backup --hook\n"; string(got) != want {
				t.Errorf("the hook ran %q, want %q", got, want)
			}
		}
	})
}

func TestPluginHookSavesACopyFromAFallbackFolder(t *testing.T) {
	forEachAgent(t, func(t *testing.T, hook hookHandler) {
		r := newHookRun(t)
		installReal(t, filepath.Join(r.home, "go/bin"))
		r.run(t, hook)
		if !r.saved(t) {
			t.Error("no copy was saved")
		}
	})
}

func TestPluginHookIsSilentWhenConsigneCannotRun(t *testing.T) {
	forEachAgent(t, func(t *testing.T, hook hookHandler) {
		t.Run("not installed", func(t *testing.T) {
			newHookRun(t).run(t, hook)
		})
		t.Run("no HOME", func(t *testing.T) {
			r := newHookRun(t)
			r.env = []string{"PATH=" + r.path}
			r.run(t, hook)
		})
		t.Run("failing", func(t *testing.T) {
			r := newHookRun(t)
			install(t, r.path, "echo out; echo err >&2; exit 2")
			r.run(t, hook)
		})
		t.Run("killed", func(t *testing.T) {
			r := newHookRun(t)
			install(t, r.path, "kill -9 $$")
			r.run(t, hook)
		})
	})
}

// An agent that waits longer than the command does would hold up a session.
func TestPluginHooksAreCommandsWithATimeout(t *testing.T) {
	forEachAgent(t, func(t *testing.T, hook hookHandler) {
		if hook.Type != "command" || hook.Timeout < int(hookWait.Seconds()) || hook.Timeout > 30 {
			t.Errorf("hook = %+v, want a command with a timeout from %v to 30s", hook, hookWait)
		}
	})
}

// The marketplaces sit at the repository root, and offer consigne@consigne.
func TestMarketplacesOfferThePlugin(t *testing.T) {
	type offer struct {
		Name   string `json:"name"`
		Source any    `json:"source"`
	}
	for file, source := range map[string]func(any) any{
		".claude-plugin/marketplace.json": func(s any) any { return s },
		".agents/plugins/marketplace.json": func(s any) any {
			m, _ := s.(map[string]any)
			return m["path"]
		},
	} {
		t.Run(file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(repoRoot, file))
			if err != nil {
				t.Fatal(err)
			}
			var market struct {
				Name    string  `json:"name"`
				Plugins []offer `json:"plugins"`
			}
			if err := json.Unmarshal(data, &market); err != nil {
				t.Fatal(err)
			}
			if market.Name != "consigne" || len(market.Plugins) != 1 || market.Plugins[0].Name != "consigne" {
				t.Fatalf("marketplace = %+v, want consigne offering consigne", market)
			}
			if got := source(market.Plugins[0].Source); got != "./plugins/consigne" {
				t.Errorf("source = %v, want ./plugins/consigne", got)
			}
		})
	}
}

// pluginManifests are the manifests each agent reads: Claude Code, Codex and
// Antigravity. A plugin.json at the plugin's root would take over in Codex,
// and there the hooks.json beside it would have to be in the portable format.
var pluginManifests = []string{
	".claude-plugin/plugin.json",
	".codex-plugin/plugin.json",
	".antigravity-plugin/plugin.json",
}

func TestPluginManifests(t *testing.T) {
	for _, file := range pluginManifests {
		t.Run(file, func(t *testing.T) {
			var manifest struct {
				Schema      string            `json:"$schema"`
				Name        string            `json:"name"`
				DisplayName string            `json:"displayName"`
				Version     string            `json:"version"`
				Description string            `json:"description"`
				Author      map[string]string `json:"author"`
				Homepage    string            `json:"homepage"`
				Repository  string            `json:"repository"`
				License     string            `json:"license"`
				Keywords    []string          `json:"keywords"`
				Interface   map[string]any    `json:"interface"`
			}
			readJSON(t, filepath.Join(pluginDir, file), &manifest)
			if manifest.Name != "consigne" || manifest.Version == "" || manifest.Description == "" {
				t.Errorf("manifest = %+v, want a name, version and description", manifest)
			}
		})
	}
	if _, err := os.Stat(pluginDir + "/plugin.json"); err == nil {
		t.Error("the plugin has a plugin.json at its root")
	}
}

// release-please writes the release's version to its own manifest and, through
// extra-files, to each of the plugin's. Agents offer an update when it changes.
func TestPluginVersionsMatchTheRelease(t *testing.T) {
	var released map[string]string
	readJSON(t, repoRoot+"/.release-please-manifest.json", &released)
	for _, file := range pluginManifests {
		data, err := os.ReadFile(filepath.Join(pluginDir, file))
		if err != nil {
			t.Fatal(err)
		}
		var manifest struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.Version != released["."] {
			t.Errorf("%s has version %q, but the release is %q: is it in extra-files in release-please-config.json?",
				file, manifest.Version, released["."])
		}
	}
}
