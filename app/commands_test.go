// SPDX-License-Identifier: MIT
// AI-Generated: true

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/cli"
	"github.com/eomecon/xylem/internal/i18n"
)

func TestHelpListsGatewayDockerUpdate(t *testing.T) {
	cmd := newRootCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"gateway", "docker", "update", "upgrade", "serve"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help missing %s:\n%s", want, out)
		}
	}
}

func TestSubcommandHelpParsesGatewayAndDocker(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"gateway", "--help"}, []string{"docker", "--addr"}},
		{[]string{"docker", "--help"}, []string{"--port", "--image", "--data", "--name", "--dry-run"}},
		{[]string{"gateway", "docker", "--help"}, []string{"--port", "--dry-run"}},
		{[]string{"update", "--help"}, []string{"update", "gateway", "2.10.2", "xylem.gateway=1"}},
		{[]string{"upgrade", "--help"}, []string{"upgrade", "gateway", "2.10.2", "xylem.gateway=1"}},
	}
	for _, tc := range cases {
		cmd := newRootCmd()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetErr(&buf)
		cmd.SetArgs(tc.args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		out := buf.String()
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Fatalf("%v missing %s:\n%s", tc.args, want, out)
			}
		}
	}
}

func TestTUIHelpMentionsRememberAndPaste(t *testing.T) {
	// Help is rendered from the text captured when the command tree is built.
	// --help returns before PersistentPreRun, so the language has to be set first,
	// the same way main's preparseLang does.
	prev := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(prev) })
	cases := []struct {
		lang, remember, paste string
	}{
		{"zh", "记住", "粘贴"},
		{"en", "remembers", "paste"},
	}
	for _, tc := range cases {
		preparseLang([]string{"xylem", "--lang", tc.lang, "tui", "--help"})
		cmd := newRootCmd()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetErr(&buf)
		cmd.SetArgs([]string{"tui", "--help"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("lang %s: %v", tc.lang, err)
		}
		out := buf.String()
		if !strings.Contains(out, tc.remember) || !strings.Contains(out, tc.paste) {
			t.Fatalf("lang %s help missing remember/paste:\n%s", tc.lang, out)
		}
	}
}

func TestTUIGatewayFlagUsesChanged(t *testing.T) {
	dir := t.TempDir()
	// ResolveTUIGateway reads the client root and, when it has no tui-gateway,
	// the legacy ~/.xylem copy, which follows HOME. Isolating only the xylem
	// overrides leaves the real file readable, so the "unset flag" case sees a
	// machine's stored address instead of the env/default one.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XYLEM_CONFIG_DIR", dir)
	t.Setenv("XYLEM_HOME", dir)
	t.Setenv("XYLEM_GATEWAY_URL", "http://from-env:10178")

	got, out, err := prepareTUIForTest(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://from-env:10178" {
		t.Fatalf("unset flag = %q", got)
	}
	if !strings.Contains(out, "http://from-env:10178") {
		t.Fatalf("startup line = %q", out)
	}
	if _, statErr := os.Stat(cli.TUIGatewayPath()); !os.IsNotExist(statErr) {
		t.Fatal("env address was written")
	}

	got, out, err = prepareTUIForTest(t, []string{"--gateway", "host:10178"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://host:10178" || !strings.Contains(out, "http://host:10178") {
		t.Fatalf("first write got=%q out=%q", got, out)
	}

	got, _, err = prepareTUIForTest(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://host:10178" {
		t.Fatalf("second read = %q, want remembered", got)
	}

	got, _, err = prepareTUIForTest(t, []string{"--gateway", "https://other.example:9"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://other.example:9" {
		t.Fatalf("overwrite = %q", got)
	}

	_, out, err = prepareTUIForTest(t, []string{"--gateway", "ftp://no.example"})
	if err == nil {
		t.Fatal("accepted ftp address")
	}
	if out != "" {
		t.Fatalf("invalid address printed %q", out)
	}
	body, readErr := os.ReadFile(cli.TUIGatewayPath())
	if readErr != nil || string(body) != "https://other.example:9\n" {
		t.Fatalf("illegal write changed file: %q err=%v", body, readErr)
	}
	for _, name := range []string{"config.json", "credentials.json"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(statErr) {
			t.Fatalf("%s was written", name)
		}
	}
}

func prepareTUIForTest(t *testing.T, args []string) (string, string, error) {
	t.Helper()
	cmd := newRootCmd()
	sub, _, err := cmd.Find([]string{"tui"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	sub.SetOut(&buf)
	if err := sub.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	gw, err := prepareTUIGateway(sub)
	return gw, buf.String(), err
}

func TestDockerCommandDryRunParses(t *testing.T) {
	cmd := newRootCmd()
	sub, _, err := cmd.Find([]string{"gateway", "docker"})
	if err != nil {
		t.Fatal(err)
	}
	if err := sub.ParseFlags([]string{
		"--dry-run",
		"--port", "19991",
		"--data", t.TempDir(),
		"--image", "xylem-gateway:test",
		"--name", "xylem-gw-test",
	}); err != nil {
		t.Fatal(err)
	}
	port, err := sub.Flags().GetInt("port")
	if err != nil || port != 19991 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	dry, err := sub.Flags().GetBool("dry-run")
	if err != nil || !dry {
		t.Fatalf("dry-run=%v err=%v", dry, err)
	}
	image, _ := sub.Flags().GetString("image")
	name, _ := sub.Flags().GetString("name")
	if image != "xylem-gateway:test" || name != "xylem-gw-test" {
		t.Fatalf("image=%s name=%s", image, name)
	}
}

func TestUpdateRejectsUnknownArgs(t *testing.T) {
	cases := [][]string{
		{"update", "latest"},
		{"update", "2.10"},
		{"update", "2.10.2-rc1"},
		{"upgrade", "gateway", "gateway"},
		{"update", "2.10.2", "2.10.3"},
		{"upgrade", "nope"},
	}
	for _, args := range cases {
		cmd := newRootCmd()
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("%v was accepted", args)
		}
	}
}

func TestDockerRejectsUnknownFlag(t *testing.T) {
	cmd := newRootCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"docker", "--not-a-flag"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("unknown flag was accepted")
	}
}

func TestCommandsAreRegistered(t *testing.T) {
	cmd := newRootCmd()
	paths := [][]string{
		{"gateway"},
		{"docker"},
		{"gateway", "docker"},
		{"update"},
		{"upgrade"},
		{"serve"},
	}
	for _, path := range paths {
		found, _, err := cmd.Find(path)
		if err != nil {
			t.Fatalf("%v: %v", path, err)
		}
		if found.Name() != path[len(path)-1] {
			t.Fatalf("%v resolved to %s", path, found.Name())
		}
	}
}
