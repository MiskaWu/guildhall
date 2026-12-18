package knowledge_test

import (
	"testing"

	"guildhall/internal/knowledge"
	"guildhall/internal/knowledge/knowledgetest"
)

// TestModel checks the library over an in-memory repository against the
// independent model in knowledgetest. The name is checked by tools/verify.mjs.
func TestModel(t *testing.T) {
	knowledgetest.Run(t, func(*testing.T) knowledge.Library {
		return knowledge.NewLibrary(knowledge.NewMemoryRepository())
	}, 6)
}
