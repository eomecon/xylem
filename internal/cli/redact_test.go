// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"strings"
	"testing"
)

func TestRedactSecretsJSON(t *testing.T) {
	in := `{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "1HbyGRdUtOnEMmqOn_XLxHfwI0oyLWHxrwuxdE9wjpc",
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:10178",
    "ANTHROPIC_MODEL": "xylem-auto-1.1"
  }
}`
	out, n := RedactSecrets(in)
	if n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	if strings.Contains(out, "1HbyGRdUtOnEMmqOn") {
		t.Fatalf("token leaked:\n%s", out)
	}
	if !strings.Contains(out, `"ANTHROPIC_AUTH_TOKEN": "***"`) {
		t.Fatalf("token line not masked:\n%s", out)
	}
	// Non-credential neighbours are untouched.
	if !strings.Contains(out, `"ANTHROPIC_BASE_URL": "http://127.0.0.1:10178"`) {
		t.Fatalf("base URL was changed:\n%s", out)
	}
	if !strings.Contains(out, `"ANTHROPIC_MODEL": "xylem-auto-1.1"`) {
		t.Fatalf("model was changed:\n%s", out)
	}
}

func TestRedactSecretsTOML(t *testing.T) {
	in := `model = 'xylem-auto-1.1'
api_key = "sk-proj-ABCDEF123456"
model_provider = 'xylem'`
	out, n := RedactSecrets(in)
	if n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	if strings.Contains(out, "sk-proj-ABCDEF123456") {
		t.Fatalf("key leaked:\n%s", out)
	}
	if !strings.Contains(out, `api_key = "***"`) {
		t.Fatalf("api_key line not masked:\n%s", out)
	}
	if !strings.Contains(out, "model = 'xylem-auto-1.1'") {
		t.Fatalf("model line changed:\n%s", out)
	}
}

func TestRedactSecretsYAML(t *testing.T) {
	in := `model:
  default: xylem-auto-1.1
  api_key: sk-live-0123456789
  api_mode: chat_completions`
	out, n := RedactSecrets(in)
	if n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	if strings.Contains(out, "sk-live-0123456789") {
		t.Fatalf("key leaked:\n%s", out)
	}
	if !strings.Contains(out, "  api_key: ***") {
		t.Fatalf("api_key line not masked:\n%s", out)
	}
	if !strings.Contains(out, "  api_mode: chat_completions") {
		t.Fatalf("api_mode line changed:\n%s", out)
	}
}

func TestRedactSecretsExport(t *testing.T) {
	in := `export XYLEM_GATEWAY_KEY=abcdef123456
export XYLEM_HOME=/home/me/.xylem`
	out, n := RedactSecrets(in)
	if n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	if strings.Contains(out, "abcdef123456") {
		t.Fatalf("key leaked:\n%s", out)
	}
	if !strings.Contains(out, "export XYLEM_GATEWAY_KEY=***") {
		t.Fatalf("export line not masked:\n%s", out)
	}
	if !strings.Contains(out, "export XYLEM_HOME=/home/me/.xylem") {
		t.Fatalf("unrelated export changed:\n%s", out)
	}
}

// TestRedactSecretsShortValueUntouched covers the length gate: a boolean-ish
// value on a credential-looking key is configuration, not a secret.
func TestRedactSecretsShortValueUntouched(t *testing.T) {
	for _, in := range []string{
		`  "key": "on"`,
		`key = "on"`,
		`key: on`,
		`key: true`,
		`secret: "no"`,
	} {
		out, n := RedactSecrets(in)
		if n != 0 {
			t.Fatalf("%q masked %d short values", in, n)
		}
		if out != in {
			t.Fatalf("%q changed to %q", in, out)
		}
	}
}

func TestRedactSecretsIdempotent(t *testing.T) {
	in := `{"env":{"ANTHROPIC_AUTH_TOKEN":"1HbyGRdUtOnEMmqOn","API_KEY":"abcdef123456"}}`
	once, n1 := RedactSecrets(in)
	if n1 != 2 {
		t.Fatalf("first pass count = %d, want 2", n1)
	}
	twice, n2 := RedactSecrets(once)
	if n2 != 0 {
		t.Fatalf("second pass masked %d values", n2)
	}
	if once != twice {
		t.Fatalf("not idempotent:\n%s\n---\n%s", once, twice)
	}
	if strings.Contains(twice, "1HbyGRdUtOnEMmqOn") || strings.Contains(twice, "abcdef123456") {
		t.Fatalf("value survived:\n%s", twice)
	}
}

func TestRedactSecretsAuthorizationKeepsScheme(t *testing.T) {
	in := "    Authorization: Bearer 1HbyGRdUtOnEMmqOn"
	out, n := RedactSecrets(in)
	if n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	if strings.Contains(out, "1HbyGRdUtOnEMmqOn") {
		t.Fatalf("token leaked:\n%s", out)
	}
	if !strings.Contains(out, "Bearer ***") {
		t.Fatalf("scheme word lost:\n%s", out)
	}
	if !strings.HasPrefix(out, "    Authorization: ") {
		t.Fatalf("indentation or key changed: %q", out)
	}

	// The JSON shape used by the agent configs keeps its scheme too.
	j := `{"headers":{"Authorization":"Bearer 1HbyGRdUtOnEMmqOn"}}`
	jout, jn := RedactSecrets(j)
	if jn != 1 {
		t.Fatalf("json count = %d", jn)
	}
	if strings.Contains(jout, "1HbyGRdUtOnEMmqOn") {
		t.Fatalf("json token leaked: %s", jout)
	}
	if !strings.Contains(jout, `"Bearer ***"`) {
		t.Fatalf("json authorization not masked as expected:\n%s", jout)
	}
}

func TestRedactSecretsLeavesEverythingElseAlone(t *testing.T) {
	in := `<a href="https://example.com/x?a=1&b=2">click</a>`
	out, n := RedactSecrets(in)
	if n != 0 || out != in {
		t.Fatalf("markup changed: %q (n=%d)", out, n)
	}
	if out, n := RedactSecrets(""); n != 0 || out != "" {
		t.Fatalf("empty input = %q/%d", out, n)
	}
}

func TestIsCredentialKey(t *testing.T) {
	yes := []string{
		"ANTHROPIC_AUTH_TOKEN", "anthropic_auth_token", "api_key", "API-KEY",
		"x-api-key", "X_API_KEY", "token", "client_secret", "password",
		"passwd", "Authorization", "XYLEM_GATEWAY_KEY", "authToken",
	}
	for _, k := range yes {
		if !isCredentialKey(k) {
			t.Fatalf("%q not recognized as a credential key", k)
		}
	}
	no := []string{"MONKEY", "monkey", "keyboard", "max_tokens", "model", "base_url", "api_mode", "home"}
	for _, k := range no {
		if isCredentialKey(k) {
			t.Fatalf("%q wrongly recognized as a credential key", k)
		}
	}
}
