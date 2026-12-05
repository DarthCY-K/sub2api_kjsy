package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWriteModelsListIncludesCapabilities(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	reasoning := true
	capabilities := map[string]service.ModelCapabilityView{
		"deepseek-v4.1-flash": {
			InputModalities: []string{"text", "image"},
			ContextWindow:   1000000,
			MaxOutputTokens: 384000,
			Reasoning:       &reasoning,
		},
	}

	writeModelsList(ctx, service.PlatformOpenCodeGo, []string{"deepseek-v4.1-flash", "text-only-model"}, capabilities)

	require.Equal(t, 200, recorder.Code)
	var payload struct {
		Object string           `json:"object"`
		Data   []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &payload))
	require.Equal(t, "list", payload.Object)
	require.Len(t, payload.Data, 2)

	enriched := payload.Data[0]
	require.Equal(t, "deepseek-v4.1-flash", enriched["id"])
	require.Equal(t, "2024-01-01T00:00:00Z", enriched["created_at"])
	require.Equal(t, []any{"text", "image"}, enriched["input_modalities"])
	require.Equal(t, map[string]any{"input": []any{"text", "image"}, "output": []any{"text"}}, enriched["modalities"])
	require.Equal(t, float64(1000000), enriched["context_window"])
	require.Equal(t, float64(384000), enriched["max_output_tokens"])
	require.Equal(t, true, enriched["reasoning"])

	unknown := payload.Data[1]
	require.Equal(t, "text-only-model", unknown["id"])
	require.NotContains(t, unknown, "input_modalities")
	require.NotContains(t, unknown, "context_window")
}

func TestWriteOpenAIModelsListIncludesCapabilities(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	capabilities := map[string]service.ModelCapabilityView{
		"gpt-6.2-sol": {InputModalities: []string{"text", "image"}, ContextWindow: 500000},
	}

	writeOpenAIModelsList(ctx, []string{"gpt-6.2-sol"}, capabilities)

	require.Equal(t, 200, recorder.Code)
	var payload struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &payload))
	require.Len(t, payload.Data, 1)
	require.Equal(t, []any{"text", "image"}, payload.Data[0]["input_modalities"])
	require.Equal(t, float64(500000), payload.Data[0]["context_window"])
	// Existing OpenAI model entry shape is preserved alongside the new fields.
	require.Equal(t, "model", payload.Data[0]["object"])
	require.Equal(t, "openai", payload.Data[0]["owned_by"])
}
