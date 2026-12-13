package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// storage 段要能加载、读回，并在保存时原样写回 —— provider 的编辑保存整份
// configFile，丢段就意味着 provider 一变，SurrealDB 配置被静默抹掉。
func TestStorageSectionLoadsAndRoundTrips(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{
  "providers": [],
  "routing": {},
  "storage": {
    "surrealdb": {
      "enable": true,
      "endpoint": "ws://127.0.0.1:20202",
      "namespace": "xylem",
      "database": "gateway",
      "retention_days": 7,
      "batch_size": 50
    }
  }
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}

	s := reg.StorageConfig()
	if !s.SurrealDB.IsEnabled() {
		t.Fatal("storage.surrealdb.enable not loaded")
	}
	if s.SurrealDB.Enable == nil {
		t.Fatal("explicit enable:true must stay distinguishable from the default")
	}
	if s.SurrealDB.Endpoint != "ws://127.0.0.1:20202" ||
		s.SurrealDB.Namespace != "xylem" ||
		s.SurrealDB.Database != "gateway" ||
		s.SurrealDB.RetentionDays != 7 ||
		s.SurrealDB.BatchSize != 50 {
		t.Fatalf("storage section not loaded correctly: %+v", s.SurrealDB)
	}

	// 保存路径：configToFile 必须带回 storage 段
	cf := configToFile(reg)
	if !cf.Storage.SurrealDB.IsEnabled() || cf.Storage.SurrealDB.Endpoint == "" ||
		cf.Storage.SurrealDB.RetentionDays != 7 {
		t.Fatalf("storage section dropped on save: %+v", cf.Storage.SurrealDB)
	}

	// 写回再读：完整往返
	if err := reg.fileSave(cf); err != nil {
		t.Fatal(err)
	}
	reg2, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := reg2.StorageConfig()
	if !s2.SurrealDB.IsEnabled() || s2.SurrealDB.RetentionDays != 7 || s2.SurrealDB.BatchSize != 50 {
		t.Fatalf("storage section lost after save: %+v", s2.SurrealDB)
	}
}

// 没有 storage 段的旧配置文件必须照样工作，且默认视为开启（2.9.0 起默认开）。
func TestStorageSectionAbsentDefaultsOn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	s := reg.StorageConfig()
	if !s.SurrealDB.IsEnabled() {
		t.Fatal("missing storage section must default to enabled")
	}
	if s.SurrealDB.Enable != nil {
		t.Fatalf("absent enable must load as nil, not %v", *s.SurrealDB.Enable)
	}
}

// 显式 "enable": false 是用户的决定，必须活着穿过 GET /api/config、SaveConfig 和
// 磁盘：默认开不能把它抹平成 true。
func TestExplicitSurrealDBDisableSurvivesRoundTrip(t *testing.T) {
	path := writeConfig(t, `{"providers":[],"storage":{"surrealdb":{"enable":false,"endpoint":"ws://127.0.0.1:20202"}}}`)
	reg, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	InitRegistry(reg)
	if reg.StorageConfig().SurrealDB.IsEnabled() {
		t.Fatal("explicit enable:false must load as disabled")
	}

	body, err := GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		Storage struct {
			SurrealDB struct {
				Enable *bool `json:"enable"`
			} `json:"surrealdb"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatal(err)
	}
	if view.Storage.SurrealDB.Enable == nil || *view.Storage.SurrealDB.Enable {
		t.Fatalf("GET /api/config dropped the explicit enable:false: %s", body)
	}

	// 原样提交回去，磁盘和重新加载的 registry 都必须是关。
	if err := SaveConfig(body); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk struct {
		Storage struct {
			SurrealDB struct {
				Enable *bool `json:"enable"`
			} `json:"surrealdb"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.Storage.SurrealDB.Enable == nil || *onDisk.Storage.SurrealDB.Enable {
		t.Fatalf("saved config lost the explicit enable:false: %s", raw)
	}
	reg2, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if reg2.StorageConfig().SurrealDB.IsEnabled() {
		t.Fatal("explicit disable was flattened back to the default after save")
	}
}
