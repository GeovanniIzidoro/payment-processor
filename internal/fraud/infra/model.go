package infra

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/huncoding/payment-processor-course/internal/fraude/domain"
)

//go:embed default_model.json
var defaultModel []byte

// LoadModel loads the model from the given path. If path is empty, the default
// model is loaded.
func LoadModel(path string) (*domain.TreeModel, error) {
	data := defaultModel
	if path != "" {
		var err error
		// #nosec G304 -- MODEL_PATH is an explicit operator-configured path.
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("model: failed to load model: %w", err)
		}
	}

	return domain.ParseTreeModel(data)
}
