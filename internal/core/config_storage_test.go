package core

import (
	"os"
	"strings"
	"testing"
)

// An old config.json may still carry storage.surrealdb. Decoding ignores that
// section, startup succeeds, and the next save drops it. The provider list
// must survive that round trip.
func TestLegacySurrealSectionDoesNotBlockLoad(t *testing.T) {
	path := writeConfig(t, `{
  "providers": [{"name": "p", "api_type": "openai", "base_url": "http://example", "models": []}],
  "storage": {"surrealdb": {"enable": true, "endpoint": "ws://127.0.0.1:20202"}}
}`)
	reg, err := LoadRegistry(path)
	if err != nil {
		t.Fatalf("LoadRegistry: %v", err)
	}
	if _, ok := reg.Providers["p"]; !ok {
		t.Fatal("provider p was dropped while ignoring storage.surrealdb")
	}
	InitRegistry(reg)

	body, err := GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if strings.Contains(strings.ToLower(string(body)), "surreal") {
		t.Fatalf("GetConfig still exposes the legacy section: %s", body)
	}
	if err := SaveConfig(body); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(data)), "surreal") || strings.Contains(string(data), `"storage"`) {
		t.Fatalf("saved config still has the legacy section: %s", data)
	}
	reg2, err := LoadRegistry(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, ok := reg2.Providers["p"]; !ok {
		t.Fatal("provider p lost after the section was dropped")
	}
}

// An old config.json may still carry trajectory and knowledge. Decoding ignores
// both sections, startup succeeds, and the next save drops them. The provider
// list must survive that round trip.
func TestLegacyTrajectoryAndKnowledgeSectionsDoNotBlockLoad(t *testing.T) {
	path := writeConfig(t, `{
  "providers": [{"name": "p", "api_type": "openai", "base_url": "http://example", "models": []}],
  "trajectory": {"enable": true, "retention_days": 14},
  "knowledge": {"enabled": true, "min_confidence": 0.5, "max_injects": 3, "cross_repo": false}
}`)
	reg, err := LoadRegistry(path)
	if err != nil {
		t.Fatalf("LoadRegistry: %v", err)
	}
	if _, ok := reg.Providers["p"]; !ok {
		t.Fatal("provider p was dropped while ignoring trajectory and knowledge")
	}
	InitRegistry(reg)

	body, err := GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if strings.Contains(string(body), "trajectory") || strings.Contains(string(body), "knowledge") {
		t.Fatalf("GetConfig still exposes the legacy sections: %s", body)
	}
	if err := SaveConfig(body); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "trajectory") || strings.Contains(string(data), "knowledge") {
		t.Fatalf("saved config still has the legacy sections: %s", data)
	}
	reg2, err := LoadRegistry(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, ok := reg2.Providers["p"]; !ok {
		t.Fatal("provider p lost after the sections were dropped")
	}
}
