package core

import (
	"os"
	"testing"
)

func TestReloadConfigReadsDiskAndKeepsMemoryOnBadFile(t *testing.T) {
	path := writeConfig(t, buildConfig("http://127.0.0.1:1"))
	reg, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	InitRegistry(reg)

	updated := `{
  "providers": [
    {
      "name": "openai-gpt",
      "api_type": "openai",
      "base_url": "http://127.0.0.1:1",
      "timeout_ms": 5000,
      "models": [
        {"name":"gpt-4o","display":"GPT-4o","quality":0.9,"cost":0.1,"latency_ms":700,"max_context":100000},
        {"name":"gpt-4o-mini","display":"GPT-4o mini","quality":0.5,"cost":0.03,"latency_ms":450,"max_context":100000},
        {"name":"gpt-4o-added","display":"Added","quality":0.5,"cost":0.01,"latency_ms":500,"max_context":100000}
      ]
    }
  ]
}`
	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReloadConfig(); err != nil {
		t.Fatal(err)
	}
	if !registryHasModel(t, "openai-gpt", "gpt-4o-added") {
		t.Fatal("reloaded registry is missing the model written to disk")
	}

	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReloadConfig(); err == nil {
		t.Fatal("bad config should fail reload")
	}
	if !registryHasModel(t, "openai-gpt", "gpt-4o-added") {
		t.Fatal("failed reload replaced the in-memory catalog")
	}
}

func registryHasModel(t *testing.T, provider, model string) bool {
	t.Helper()
	views, err := ListProviders()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range views {
		if p.Name != provider {
			continue
		}
		for _, m := range p.Models {
			if m.Name == model {
				return true
			}
		}
	}
	return false
}
