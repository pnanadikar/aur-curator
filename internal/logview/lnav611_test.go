package logview

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/pramod/aur-curator/internal/applog"
)

// TestLnavFormat611: contrib/lnav/aur-curator.json names the record's
// own fields as the writer writes them, and every level it writes
// (domain.md § Workspace → Logs, #611). lnav itself is not run here.
func TestLnavFormat611(t *testing.T) {
	data, err := os.ReadFile("../../contrib/lnav/aur-curator.json")
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	var f struct {
		JSON      bool              `json:"json"`
		Timestamp string            `json:"timestamp-field"`
		LevelKey  string            `json:"level-field"`
		Body      string            `json:"body-field"`
		OpID      string            `json:"opid-field"`
		Levels    map[string]string `json:"level"`
		Values    map[string]any    `json:"value"`
	}
	if err := json.Unmarshal(file["aur_curator_log"], &f); err != nil {
		t.Fatalf("aur_curator_log: %v", err)
	}
	if !f.JSON || f.Timestamp != keyTime || f.LevelKey != keyLevel || f.Body != keyMsg || f.OpID != applog.KeyTrace {
		t.Errorf("format = %+v, want json with time, level, msg and trace", f)
	}
	for lnavLevel, ours := range map[string]string{"error": "ERROR", "warning": "WARN", "info": "INFO", "debug": "DEBUG"} {
		if f.Levels[lnavLevel] != ours {
			t.Errorf("level %s = %q, want %q", lnavLevel, f.Levels[lnavLevel], ours)
		}
	}
	for _, k := range []string{applog.KeyTrace, applog.KeyOp, applog.KeyPkg, applog.KeySource} {
		if _, ok := f.Values[k]; !ok {
			t.Errorf("value %q missing", k)
		}
	}
}
