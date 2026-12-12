package openai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDefaultAccountTestModelIsAstra(t *testing.T) {
	require.Equal(t, "gpt-6-astra", DefaultTestModel)
	require.Contains(t, DefaultModelIDs(), DefaultTestModel)
}
