package service

import (
	"context"
	"strings"
)

// ModelCapabilityView is the public capability projection for one model in a
// group's catalogue. It is built from the per-account upstream model metadata
// snapshot (accounts.extra.upstream_model_metadata) that the "sync upstream
// models" admin action persists, so relays can advertise what a model actually
// accepts instead of forcing clients to guess from the model name alone.
type ModelCapabilityView struct {
	InputModalities []string
	ContextWindow   int64
	MaxOutputTokens int64
	Reasoning       *bool
}

func (v ModelCapabilityView) empty() bool {
	return len(v.InputModalities) == 0 && v.ContextWindow == 0 && v.MaxOutputTokens == 0 && v.Reasoning == nil
}

// normalizeInputModalities keeps only the modality names clients understand and
// strips media-type suffixes ("image/png" -> "image"), matching the upstream
// metadata contract (text / image).
func normalizeInputModalities(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	add := func(v string) {
		if _, ok := seen[v]; ok {
			return
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	for _, item := range raw {
		value := strings.ToLower(strings.TrimSpace(item))
		if value == "" {
			continue
		}
		if idx := strings.IndexByte(value, '/'); idx > 0 {
			value = value[:idx]
		}
		switch value {
		case "text", "image", "audio", "video", "pdf":
			add(value)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// GetModelCapabilities returns per-model capability metadata for a group's
// catalogue. Cached alongside the model list so a listing request costs the same
// account query as before. Missing metadata yields no entry (unknown, not
// "text only"); the caller keeps the field absent in that case.
func (s *GatewayService) GetModelCapabilities(ctx context.Context, groupID *int64, platform string) map[string]ModelCapabilityView {
	if s == nil || s.accountRepo == nil {
		return nil
	}
	platform = strings.TrimSpace(platform)
	cacheKey := modelsListCacheKey(groupID, platform) + "|capabilities"
	if s.modelsListCache != nil {
		if cached, found := s.modelsListCache.Get(cacheKey); found {
			if caps, ok := cached.(map[string]ModelCapabilityView); ok {
				return caps
			}
		}
	}

	var accounts []Account
	var err error
	if groupID != nil {
		accounts, err = s.accountRepo.ListSchedulableByGroupID(ctx, *groupID)
	} else {
		accounts, err = s.accountRepo.ListSchedulable(ctx)
	}
	if err != nil || len(accounts) == 0 {
		return nil
	}

	if platform != "" {
		filtered := make([]Account, 0, len(accounts))
		for i := range accounts {
			acc := &accounts[i]
			if acc.Platform == platform || mixedListingAccountAllowed(platform, acc) {
				filtered = append(filtered, *acc)
			}
		}
		accounts = filtered
	}

	caps := make(map[string]ModelCapabilityView)
	for i := range accounts {
		acc := &accounts[i]
		mapping := acc.GetModelMapping()
		if len(mapping) == 0 {
			// Passthrough accounts carry no mapping; advertise capabilities for
			// whatever their snapshot knows about by upstream id.
			snapshot := acc.GetUpstreamModelMetadataSnapshot()
			if snapshot == nil {
				continue
			}
			for modelID := range snapshot.Models {
				mergeModelCapability(caps, modelID, acc, modelID, s.billingService)
			}
			continue
		}
		for publicID, upstreamID := range mapping {
			publicID = strings.TrimSpace(publicID)
			if publicID == "" {
				continue
			}
			target := strings.TrimSpace(upstreamID)
			if target == "" {
				target = publicID
			}
			mergeModelCapability(caps, publicID, acc, target, s.billingService)
		}
	}

	if len(caps) == 0 {
		caps = nil
	}
	if s.modelsListCache != nil {
		s.modelsListCache.Set(cacheKey, caps, s.modelsListCacheTTL)
	}
	return caps
}

func mergeModelCapability(dst map[string]ModelCapabilityView, publicID string, acc *Account, upstreamID string, billing *BillingService) {
	md, ok := acc.GetUpstreamModelMetadata(upstreamID)
	if !ok && upstreamID != publicID {
		md, ok = acc.GetUpstreamModelMetadata(publicID)
	}
	if !ok {
		return
	}
	current := dst[publicID]
	if len(current.InputModalities) == 0 {
		current.InputModalities = normalizeInputModalities(md.InputModalities)
	}
	if current.ContextWindow == 0 {
		current.ContextWindow = firstPositiveInt64(md.ContextWindow, md.MaxContextWindow)
	}
	if current.MaxOutputTokens == 0 {
		current.MaxOutputTokens = md.MaxOutputTokens
	}
	// OpenAI Codex manifest 的 context_window 是 Codex CLI 的工作窗口
	// （272K/500K，随自动压缩策略变化），不是公开 API 的实际输入上限。
	// 对 OpenAI 账号，以模型目录声明的 max_input_tokens / max_output_tokens
	// 覆盖，避免客户端按过小的 Codex 窗口提前压缩上下文。
	if acc.Platform == PlatformOpenAI && billing != nil {
		if in, out := lookupOpenAIModelTokenLimits(billing, upstreamID, publicID); in > 0 || out > 0 {
			if in > 0 {
				current.ContextWindow = in
			}
			if out > 0 {
				current.MaxOutputTokens = out
			}
		}
	}
	if current.Reasoning == nil && md.Reasoning != nil {
		value := *md.Reasoning
		current.Reasoning = &value
	}
	if !current.empty() {
		dst[publicID] = current
	}
}

func lookupOpenAIModelTokenLimits(billing *BillingService, upstreamID, publicID string) (int64, int64) {
	in, out := billing.GetModelTokenLimits(upstreamID)
	if in > 0 || out > 0 {
		return in, out
	}
	if publicID != upstreamID {
		return billing.GetModelTokenLimits(publicID)
	}
	return 0, 0
}

func firstPositiveInt64(values ...int64) int64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}
