package infra

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/fraude/domain"
)

func TestLoadModel(t *testing.T) {
	dir := t.TempDir()
	validPath := filepath.Join(dir, "model.json")
	if err := os.WriteFile(validPath, defaultModel, 0o600); err != nil {
		t.Fatalf("write valid model: %v", err)
	}
	invalidPath := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalidPath, []byte(`{invalid`), 0o600); err != nil {
		t.Fatalf("write invalid model: %v", err)
	}

	tests := []struct {
		name      string
		path      string
		wantErr   bool
		errSubstr string
	}{
		{name: "loads embedded default model when path is empty", path: ""},
		{name: "loads model from file path", path: validPath},
		{name: "missing file returns wrapped read error", path: filepath.Join(dir, "missing.json"), wantErr: true, errSubstr: "failed to load model"},
		{name: "invalid JSON returns parse error", path: invalidPath, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model, err := LoadModel(tt.path)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("LoadModel(%q) error = nil, want error", tt.path)
				}
				if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
					t.Fatalf("LoadModel(%q) error = %q, want substring %q", tt.path, err.Error(), tt.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadModel(%q) error = %v", tt.path, err)
			}
			if model == nil || model.Features != domain.FeatureCount || len(model.Trees) == 0 {
				t.Fatalf("LoadModel(%q) = %#v, want valid tree model", tt.path, model)
			}
		})
	}
}
