package service

import (
	"context"
	"testing"
	"time"

	gocache "github.com/patrickmn/go-cache"
	"github.com/stretchr/testify/require"
)

func newCapabilityTestAccount(id int64, platform string, mapping map[string]string, models map[string]UpstreamModelMetadata) Account {
	rawMapping := make(map[string]any, len(mapping))
	for key, value := range mapping {
		rawMapping[key] = value
	}
	return Account{
		ID:          id,
		Platform:    platform,
		Credentials: map[string]any{"model_mapping": rawMapping},
		Extra: map[string]any{
			UpstreamModelMetadataExtraKey: UpstreamModelMetadataSnapshot{
				Source:   "test",
				SyncedAt: "2026-12-05T00:00:00Z",
				Models:   models,
			},
		},
	}
}

func TestNormalizeInputModalities(t *testing.T) {
	require.Equal(t, []string{"text", "image"}, normalizeInputModalities([]string{"Text", "image/png", "IMAGE", "  "}))
	require.Nil(t, normalizeInputModalities(nil))
	require.Nil(t, normalizeInputModalities([]string{"application/octet-stream"}))
}

func TestGetModelCapabilitiesFromAccountSnapshot(t *testing.T) {
	reasoning := true
	account := newCapabilityTestAccount(
		15,
		PlatformOpenCodeGo,
		map[string]string{"deepseek-v4.1-flash": "deepseek-v4.1-flash", "no-metadata": "no-metadata"},
		map[string]UpstreamModelMetadata{
			"deepseek-v4.1-flash": {
				ID:              "deepseek-v4.1-flash",
				InputModalities: []string{"text", "image/png"},
				ContextWindow:   1000000,
				MaxOutputTokens: 384000,
				Reasoning:       &reasoning,
			},
		},
	)
	repo := &modelsListAccountRepoStub{byGroup: map[int64][]Account{8: {account}}}
	svc := &GatewayService{
		accountRepo:        repo,
		modelsListCache:    gocache.New(time.Minute, time.Minute),
		modelsListCacheTTL: time.Minute,
	}

	groupID := int64(8)
	caps := svc.GetModelCapabilities(context.Background(), &groupID, PlatformOpenCodeGo)
	require.Len(t, caps, 1)
	capability, ok := caps["deepseek-v4.1-flash"]
	require.True(t, ok)
	require.Equal(t, []string{"text", "image"}, capability.InputModalities)
	require.Equal(t, int64(1000000), capability.ContextWindow)
	require.Equal(t, int64(384000), capability.MaxOutputTokens)
	require.NotNil(t, capability.Reasoning)
	require.True(t, *capability.Reasoning)
	_, hasUnknown := caps["no-metadata"]
	require.False(t, hasUnknown, "models without a snapshot entry stay unknown, not text-only")

	// Second lookup is served from the shared models-list cache.
	_ = svc.GetModelCapabilities(context.Background(), &groupID, PlatformOpenCodeGo)
	require.Equal(t, int64(1), repo.listByGroupCalls.Load())
}

func TestGetModelCapabilitiesPrefersPlatformMatch(t *testing.T) {
	reasoning := false
	openaiAccount := newCapabilityTestAccount(
		1,
		PlatformOpenAI,
		map[string]string{"shared-model": "shared-model"},
		map[string]UpstreamModelMetadata{
			"shared-model": {ID: "shared-model", InputModalities: []string{"text"}, ContextWindow: 500000, Reasoning: &reasoning},
		},
	)
	codeAccount := newCapabilityTestAccount(
		2,
		PlatformOpenCodeGo,
		map[string]string{"shared-model": "shared-model"},
		map[string]UpstreamModelMetadata{
			"shared-model": {ID: "shared-model", InputModalities: []string{"text", "image"}, ContextWindow: 1000000},
		},
	)
	repo := &modelsListAccountRepoStub{byGroup: map[int64][]Account{8: {openaiAccount, codeAccount}}}
	svc := &GatewayService{
		accountRepo:        repo,
		modelsListCache:    gocache.New(time.Minute, time.Minute),
		modelsListCacheTTL: time.Minute,
	}

	groupID := int64(8)
	caps := svc.GetModelCapabilities(context.Background(), &groupID, PlatformOpenCodeGo)
	require.Contains(t, caps, "shared-model")
	// Only the opencode_go account matches the listing platform.
	require.Equal(t, []string{"text", "image"}, caps["shared-model"].InputModalities)
	require.Equal(t, int64(1000000), caps["shared-model"].ContextWindow)
}
