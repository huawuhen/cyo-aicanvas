package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func mustEncodeModelCapabilityConfig(t *testing.T, config *ModelCapabilityConfig) string {
	t.Helper()
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestNormalizeChannelModelContract(t *testing.T) {
	channel := &model.ModelChannel{APIKey: "test-key"}
	modelKey, providerModelKey, capability, protocol, err := normalizeChannelModelContract(channel, ChannelModelRequest{
		ModelKey: "models/gpt-test", Capability: "text", Protocol: string(model.ChannelInterfaceChatCompletion),
	})
	if err != nil {
		t.Fatalf("normalizeChannelModelContract() error = %v", err)
	}
	if modelKey != "gpt-test" || providerModelKey != "gpt-test" || capability != "text" || protocol != model.ChannelInterfaceChatCompletion {
		t.Fatalf("contract = %q, %q, %q, %q", modelKey, providerModelKey, capability, protocol)
	}
}

func TestNormalizeChannelModelContractPreservesProviderModelKey(t *testing.T) {
	channel := &model.ModelChannel{APIKey: "test-key"}
	modelKey, providerModelKey, _, _, err := normalizeChannelModelContract(channel, ChannelModelRequest{
		ModelKey: "seedance-2-5-480p", ProviderModelKey: "models/doubao-seedance-2-5", Capability: "video", Protocol: string(model.ChannelInterfaceVolcengineArkVideo),
	})
	if err != nil {
		t.Fatalf("normalizeChannelModelContract() error = %v", err)
	}
	if modelKey != "seedance-2-5-480p" || providerModelKey != "doubao-seedance-2-5" {
		t.Fatalf("contract = %q, %q", modelKey, providerModelKey)
	}
}

func TestNormalizeChannelModelContractRejectsCapabilityMismatch(t *testing.T) {
	channel := &model.ModelChannel{APIKey: "test-key"}
	_, _, _, _, err := normalizeChannelModelContract(channel, ChannelModelRequest{
		ModelKey: "image-test", Capability: "text", Protocol: string(model.ChannelInterfaceOpenAIImage),
	})
	if err == nil {
		t.Fatal("normalizeChannelModelContract() should reject a mismatched capability")
	}
}

func TestNormalizeChannelModelContractRequiresJiMengSecret(t *testing.T) {
	channel := &model.ModelChannel{APIKey: "access-key"}
	_, _, _, _, err := normalizeChannelModelContract(channel, ChannelModelRequest{
		ModelKey: "jimeng-test", Capability: "image", Protocol: string(model.ChannelInterfaceVolcengineJiMengImage),
	})
	if err == nil {
		t.Fatal("normalizeChannelModelContract() should require JiMeng credentials")
	}
}

func TestSaveAdminChannelModelPersistsAndPublishesIcon(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "channel-1", UserID: admin.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "Test", BaseURL: "https://example.com/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	enabled := true
	saved, err := svc.SaveAdminChannelModel(admin, channel.ID, "", ChannelModelRequest{
		ModelKey: "gpt-test", DisplayName: "GPT Test", Icon: "OpenAI", Capability: "text", Protocol: string(model.ChannelInterfaceChatCompletion),
		CapabilityConfig: DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "gpt-test"),
		PriceTiers:       []ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true, Enabled: &enabled}}, Enabled: &enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Icon != "OpenAI" {
		t.Fatalf("saved icon = %q, want OpenAI", saved.Icon)
	}
	var stored model.ChannelModel
	if err := db.First(&stored, "id = ?", saved.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Icon != "OpenAI" {
		t.Fatalf("stored icon = %q, want OpenAI", stored.Icon)
	}
	public, err := svc.sanitizeChannelModel(saved)
	if err != nil {
		t.Fatal(err)
	}
	if public.Icon != "OpenAI" {
		t.Fatalf("public icon = %q, want OpenAI", public.Icon)
	}
	legacyPublic := publicChannel(channel, false, []model.ChannelModel{*saved})
	if len(legacyPublic.ModelCosts) != 1 || legacyPublic.ModelCosts[0].Icon != "OpenAI" {
		t.Fatalf("legacy public model costs = %#v", legacyPublic.ModelCosts)
	}
}

func TestSanitizeChannelModelRejectsCorruptCapabilityConfig(t *testing.T) {
	svc := &Service{}
	_, err := svc.sanitizeChannelModel(&model.ChannelModel{
		ID:                   "broken-image-model",
		Capability:           "image",
		CapabilityConfigJSON: `{`,
	})
	if err == nil {
		t.Fatal("sanitizeChannelModel() should reject corrupt capability JSON")
	}
}

func TestSanitizeChannelModelAvailabilityRequiresValidPriceTier(t *testing.T) {
	svc := &Service{}
	channelModel := &model.ChannelModel{
		ID:                    "image-model",
		ModelKey:              "image-model",
		Capability:            "image",
		Protocol:              model.ChannelInterfaceOpenAIImage,
		CapabilityConfigJSON:  mustEncodeModelCapabilityConfig(t, DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "image-model")),
		PriceConfigured:       true,
		BillingMode:           "fixed_request",
		UnitPriceMicrocredits: 10,
	}

	public, err := svc.sanitizeChannelModel(channelModel)
	if err != nil {
		t.Fatal(err)
	}
	if public.Available {
		t.Fatal("legacy scalar price must not make a system channel model available")
	}

	channelModel.PriceTiers = []model.ChannelModelPriceTier{{
		ID: "tier-1", BillingMode: "fixed_request", UnitPriceMicrocredits: 10,
		Enabled: true, PriceConfigured: true,
	}}
	public, err = svc.sanitizeChannelModel(channelModel)
	if err != nil {
		t.Fatal(err)
	}
	if !public.Available || len(public.PriceTiers) != 1 {
		t.Fatalf("valid price tier was not published: %#v", public)
	}
}

func TestChannelModelMatchesIntentUsesPersistedCapabilityContract(t *testing.T) {
	svc := &Service{}
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "image-model")
	profile.Image.References.MaxImages = 1
	channelModel := &model.ChannelModel{
		ID:                   "image-model",
		ModelKey:             "image-model",
		Capability:           "image",
		Protocol:             model.ChannelInterfaceOpenAIImage,
		CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile),
	}

	matched, err := svc.channelModelMatchesIntent(channelModel, &ModelRequestIntent{
		Capability: "image",
		Inputs:     map[string]int{"image": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if matched {
		t.Fatal("request exceeding the persisted reference-image limit should not match")
	}

	channelModel.CapabilityConfigJSON = `{`
	if _, err := svc.channelModelMatchesIntent(channelModel, &ModelRequestIntent{Capability: "image"}); err == nil {
		t.Fatal("corrupt persisted capability config should fail closed")
	}
}

func TestPublicSystemChannelCatalogIsolatesCorruptModel(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	channel := model.ModelChannel{ID: "system-channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "系统渠道"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	validConfig := mustEncodeModelCapabilityConfig(t, DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "valid-model"))
	models := []model.ChannelModel{
		{ID: "valid-model", ChannelID: channel.ID, ModelKey: "valid-model", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: validConfig, Enabled: true},
		{ID: "broken-model", ChannelID: channel.ID, ModelKey: "broken-model", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: `{`, Enabled: true},
	}
	for index := range models {
		if err := db.Create(&models[index]).Error; err != nil {
			t.Fatal(err)
		}
	}

	catalog, err := svc.publicSystemChannelCatalog(testGroupAccess(svc), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 1 || len(catalog[0].Models) != 1 || catalog[0].Models[0].ID != "valid-model" {
		t.Fatalf("catalog should retain only the valid model: %#v", catalog)
	}
}

func TestImageTestDefaultsUseModelCapability(t *testing.T) {
	tests := []struct {
		name        string
		profile     *ImageCapabilityConfig
		wantSize    string
		wantQuality string
	}{
		{
			name: "fixed 2k model",
			profile: &ImageCapabilityConfig{
				Size:    ImageSizeConfig{Parameter: "size", Default: "2048x2048"},
				Quality: ImageQualityConfig{Supported: false, Default: "auto"},
			},
			wantSize: "2048x2048",
		},
		{
			name: "provider selected size",
			profile: &ImageCapabilityConfig{
				Size:    ImageSizeConfig{Parameter: "none", Default: "auto"},
				Quality: ImageQualityConfig{Supported: false},
			},
		},
		{
			name: "gpt image capability",
			profile: &ImageCapabilityConfig{
				Size:    ImageSizeConfig{Parameter: "size", Default: "1024x1536"},
				Quality: ImageQualityConfig{Supported: true, Default: "high"},
			},
			wantSize: "1024x1536", wantQuality: "high",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			size, quality := imageTestDefaults(test.profile)
			if size != test.wantSize || quality != test.wantQuality {
				t.Fatalf("imageTestDefaults() = %q, %q; want %q, %q", size, quality, test.wantSize, test.wantQuality)
			}
		})
	}
}

func TestEnsurePreconfiguredSystemChannelsSyncsMiaowuModelsAndRetiresLegacy(t *testing.T) {
	svc, db := newChannelModelTestService(t)

	// Simulate an existing database seeded by the previous version with retired image models
	// and zero-priced fixed_request video models.
	legacyChannel := model.ModelChannel{
		ID:         "CHANNEL_000003",
		Scope:      model.ChannelScopeSystem,
		Enabled:    true,
		Name:       "喵呜渠道",
		BaseURL:    "https://api.miaowuai.store",
		APIFormat:  "openai",
		ModelsJSON: `["gpt-image-2.5-sunburst","midjourney-mj-v8.2","nano-banana-3","doubao-seedance-2.0-fast","seedance-2.0-fast","seedance-2.0-fast-slow","seedance-2.0-fast-deal","seedance-2.5-pro","seedance-2.5-deal","seedance-2.6-deal-T","seedance-2.5-flash","seedance-2.6-deal"]`,
	}
	if err := db.Create(&legacyChannel).Error; err != nil {
		t.Fatal(err)
	}
	legacyModels := []model.ChannelModel{
		{ID: "MODEL_LEGACY_1", ChannelID: legacyChannel.ID, ModelKey: "gpt-image-2.5-sunburst", ProviderModelKey: "gpt-image-2.5-sunburst", DisplayName: "GPT Image 2.5 Sunburst", Capability: "image", Protocol: "miaowu-images", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1}`},
		{ID: "MODEL_LEGACY_2", ChannelID: legacyChannel.ID, ModelKey: "midjourney-mj-v8.2", ProviderModelKey: "midjourney-mj-v8.2", DisplayName: "Midjourney V8.2", Capability: "image", Protocol: "miaowu-images", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1}`},
		{ID: "MODEL_LEGACY_3", ChannelID: legacyChannel.ID, ModelKey: "nano-banana-3", ProviderModelKey: "nano-banana-3", DisplayName: "Nano Banana 3", Capability: "image", Protocol: "miaowu-images", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1}`},
		{ID: "MODEL_LEGACY_4", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.5-flash", ProviderModelKey: "seedance-2.5-flash", DisplayName: "Seedance 2.5 Flash", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_5", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.6-deal", ProviderModelKey: "seedance-2.6-deal", DisplayName: "Seedance 2.6 Deal", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_6", ChannelID: legacyChannel.ID, ModelKey: "doubao-seedance-2.0-fast", ProviderModelKey: "doubao-seedance-2.0-fast", DisplayName: "Seedance 2.0 Fast（豆包）", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_7", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.0-fast", ProviderModelKey: "seedance-2.0-fast", DisplayName: "Seedance 2.0 Fast", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_8", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.0-fast-slow", ProviderModelKey: "seedance-2.0-fast-slow", DisplayName: "Seedance 2.0 Fast Slow", Capability: "video", Protocol: "miaowu-videos", BillingMode: "per_second", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_9", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.5-pro", ProviderModelKey: "seedance-2.5-pro", DisplayName: "Seedance 2.5 Pro", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_10", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.5-deal", ProviderModelKey: "seedance-2.5-deal", DisplayName: "Seedance 2.5 Deal", Capability: "video", Protocol: "miaowu-videos", BillingMode: "per_second", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_11", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.6-deal-T", ProviderModelKey: "seedance-2.6-deal-T", DisplayName: "Seedance 2.6 Deal T", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
		{ID: "MODEL_LEGACY_12", ChannelID: legacyChannel.ID, ModelKey: "seedance-2.0-fast-deal", ProviderModelKey: "seedance-2.0-fast-deal", DisplayName: "Seedance 2.0 Fast Deal", Capability: "video", Protocol: "miaowu-videos", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1, CapabilityConfigJSON: `{"version":1,"video":{"resolutions":["720p"]}}`},
	}
	for i := range legacyModels {
		if err := db.Create(&legacyModels[i]).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.ChannelModelPriceTier{
			ID: "TIER_LEGACY_" + legacyModels[i].ID, ChannelModelID: legacyModels[i].ID,
			SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", BillingMode: "fixed_request",
			Enabled: true, PriceConfigured: true, PriceVersion: 1,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("first EnsureSystemChannelModels() error = %v", err)
	}
	// Second run must also succeed idempotently without optimistic lock conflicts.
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("second EnsureSystemChannelModels() error = %v", err)
	}

	items, err := svc.repo.ChannelModels(legacyChannel.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	byKey := make(map[string]model.ChannelModel, len(items))
	for _, item := range items {
		byKey[item.ModelKey] = item
	}

	for _, retired := range []string{
		"gpt-image-2.5-sunburst",
		"midjourney-mj-v8.2",
		"nano-banana-3",
		"doubao-seedance-2.0-fast",
		"seedance-2.0-fast",
		"seedance-2.0-fast-slow",
		"seedance-2.0-fast-deal",
		"seedance-2.5-pro",
		"seedance-2.5-deal",
		"seedance-2.6-deal-T",
	} {
		if _, exists := byKey[retired]; exists {
			t.Fatalf("retired model %q should have been deleted", retired)
		}
	}
	if len(byKey) != 10 {
		t.Fatalf("miaowu channel model count = %d, want 10 (2 image + 8 video)", len(byKey))
	}

	gptImage2, ok := byKey["GPT-image-2"]
	if !ok {
		t.Fatalf("GPT-image-2 missing from miaowu channel")
	}
	if gptImage2.BillingMode != "fixed_request" || gptImage2.UnitPriceMicrocredits != 50_000 || len(gptImage2.PriceTiers) != 1 || gptImage2.PriceTiers[0].UnitPriceMicrocredits != 50_000 {
		t.Fatalf("GPT-image-2 pricing = mode:%s unit:%d tiers:%+v", gptImage2.BillingMode, gptImage2.UnitPriceMicrocredits, gptImage2.PriceTiers)
	}
	if !gptImage2.PriceTiers[0].CostPricing.Configured || gptImage2.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 50_000 {
		t.Fatalf("GPT-image-2 costPricing = %+v, want configured 50_000", gptImage2.PriceTiers[0].CostPricing)
	}
	imgCfg, err := DecodeModelCapabilityConfig(gptImage2.CapabilityConfigJSON)
	if err != nil || imgCfg == nil || imgCfg.Image == nil {
		t.Fatalf("GPT-image-2 capability decode error = %v", err)
	}
	if imgCfg.Image.Resolution.Default != "1080p" || len(imgCfg.Image.Size.Values) != 5 || imgCfg.Image.References.MaxImages != 5 {
		t.Fatalf("GPT-image-2 capability = %+v", imgCfg.Image)
	}

	flare, ok := byKey["GPT Image 2.6 Flare"]
	if !ok {
		t.Fatalf("GPT Image 2.6 Flare missing from miaowu channel")
	}
	if flare.ProviderModelKey != "GPT Image 2.6 Flare" || flare.DisplayName != "GPT Image 2.6 Flare" || flare.ChannelLabel != "喵呜" || flare.Protocol != "miaowu-images" {
		t.Fatalf("GPT Image 2.6 Flare identity = %+v", flare)
	}
	if flare.BillingMode != "fixed_request" || flare.UnitPriceMicrocredits != 40_000 || len(flare.PriceTiers) != 1 || flare.PriceTiers[0].UnitPriceMicrocredits != 40_000 {
		t.Fatalf("GPT Image 2.6 Flare pricing = mode:%s unit:%d tiers:%+v", flare.BillingMode, flare.UnitPriceMicrocredits, flare.PriceTiers)
	}
	if !flare.PriceTiers[0].CostPricing.Configured || flare.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 40_000 {
		t.Fatalf("GPT Image 2.6 Flare costPricing = %+v, want configured 40_000 (0%% markup)", flare.PriceTiers[0].CostPricing)
	}
	flareCfg, err := DecodeModelCapabilityConfig(flare.CapabilityConfigJSON)
	if err != nil || flareCfg == nil || flareCfg.Image == nil {
		t.Fatalf("GPT Image 2.6 Flare capability decode error = %v", err)
	}
	wantFlareRatios := []string{"1:1", "16:9", "4:3", "9:16", "3:4", "21:9"}
	if !flareCfg.Image.Resolution.Supported || !reflect.DeepEqual(flareCfg.Image.Resolution.Values, []string{"1080p"}) || flareCfg.Image.Resolution.Default != "1080p" ||
		flareCfg.Image.Size.Parameter != "aspect_ratio" || !reflect.DeepEqual(flareCfg.Image.Size.Values, wantFlareRatios) || flareCfg.Image.Size.Default != "16:9" ||
		flareCfg.Image.References.MaxImages != 10 || flareCfg.Image.MaxOutputs != 1 {
		t.Fatalf("GPT Image 2.6 Flare capability = %+v", flareCfg.Image)
	}

	flash := byKey["seedance-2.5-flash"]
	flashCfg, err := DecodeModelCapabilityConfig(flash.CapabilityConfigJSON)
	if err != nil || flashCfg == nil || flashCfg.Video == nil || len(flashCfg.Video.Resolutions) != 2 {
		t.Fatalf("seedance-2.5-flash resolutions = %+v, err=%v", flashCfg, err)
	}
	if len(flash.PriceTiers) != 2 {
		t.Fatalf("seedance-2.5-flash tiers = %d, want 2", len(flash.PriceTiers))
	}
	if tier := channelModelPriceTierForIntent(flash, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "480p"}}); tier == nil || tier.UnitPriceMicrocredits != 4_500_000 || !tier.CostPricing.Configured || tier.CostPricing.UnitPriceMicrocredits != 4_500_000 {
		t.Fatalf("seedance-2.5-flash 480p tier = %+v, want sale/cost 4_500_000", tier)
	}
	if tier := channelModelPriceTierForIntent(flash, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p"}}); tier == nil || tier.UnitPriceMicrocredits != 3_000_000 || !tier.CostPricing.Configured || tier.CostPricing.UnitPriceMicrocredits != 3_000_000 {
		t.Fatalf("seedance-2.5-flash 720p tier = %+v, want sale/cost 3_000_000", tier)
	}

	deal26 := byKey["seedance-2.6-deal"]
	if !deal26.ReferenceVideoBilling || deal26.BillingMode != "per_second" || len(deal26.PriceTiers) != 3 {
		t.Fatalf("seedance-2.6-deal = ref:%v mode:%s tiers:%d", deal26.ReferenceVideoBilling, deal26.BillingMode, len(deal26.PriceTiers))
	}
	if tier := channelModelPriceTierForIntent(deal26, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "4K"}}); tier == nil || tier.UnitPriceMicrocredits != 3_000_000 || tier.ReferenceVideoUnitPriceMicrocredits != 3_000_000 || !tier.CostPricing.Configured || tier.CostPricing.UnitPriceMicrocredits != 3_000_000 || tier.CostPricing.ReferenceVideoUnitPriceMicrocredits != 3_000_000 {
		t.Fatalf("seedance-2.6-deal 4K tier = %+v, want sale/cost 3_000_000", tier)
	}

	// Verify applied preset hashes were persisted for legacy instance upgrade.
	hashSetting, err := svc.repo.SystemSettingOptional(preconfiguredChannelModelHashesKey)
	if err != nil || hashSetting == nil || hashSetting.ValueJSON == "" {
		t.Fatalf("expected preset hash setting to be persisted, got setting=%+v err=%v", hashSetting, err)
	}
}

func TestEnsurePreconfiguredSystemChannelsPreservesAdminPriceEditsAndAppliesHashUpdates(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}

	// Step 1: initial sync on a clean DB writes presets and persists hashes.
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("initial EnsureSystemChannelModels() error = %v", err)
	}

	channels, err := svc.repo.SystemChannels(true)
	if err != nil {
		t.Fatal(err)
	}
	var miaowuChannel model.ModelChannel
	for _, ch := range channels {
		if ch.BaseURL == "https://api.miaowuai.store" {
			miaowuChannel = ch
			break
		}
	}
	if miaowuChannel.ID == "" {
		t.Fatal("miaowu channel not found")
	}

	gptImage2, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuChannel.ID, "GPT-image-2")
	if err != nil {
		t.Fatal(err)
	}
	newSale := int64(60_000)
	if updated, err := svc.RepriceAdminChannelModels(admin, miaowuChannel.ID, []ChannelModelRepriceRequest{{
		ModelID:      gptImage2.ID,
		PriceVersion: gptImage2.PriceVersion,
		PriceTiers: []ChannelModelTierRepriceRequest{{
			ID:           gptImage2.PriceTiers[0].ID,
			PriceVersion: gptImage2.PriceTiers[0].PriceVersion,
			Prices:       map[string]*int64{"unitPriceMicrocredits": &newSale},
		}},
	}}); err != nil || updated != 1 {
		t.Fatalf("RepriceAdminChannelModels() = %d, err = %v", updated, err)
	}

	// Step 2: restart with unchanged code presets must NOT overwrite the admin's sale price edit.
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("restart EnsureSystemChannelModels() error = %v", err)
	}
	afterRestart, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuChannel.ID, "GPT-image-2")
	if err != nil {
		t.Fatal(err)
	}
	if afterRestart.UnitPriceMicrocredits != 60_000 || len(afterRestart.PriceTiers) != 1 || afterRestart.PriceTiers[0].UnitPriceMicrocredits != 60_000 {
		t.Fatalf("admin sale price overwritten on restart: unit=%d tiers=%+v", afterRestart.UnitPriceMicrocredits, afterRestart.PriceTiers)
	}
	if !afterRestart.PriceTiers[0].CostPricing.Configured || afterRestart.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 50_000 {
		t.Fatalf("cost pricing lost on restart: %+v", afterRestart.PriceTiers[0].CostPricing)
	}

	// Step 3: when a code preset changes for one model, only that model updates while another model's admin edit stays intact.
	customV1 := []preConfiguredChannel{{
		name:    "自定义测试渠道",
		baseURL: "https://custom-hash.example.invalid",
		models: []preChannelModel{
			{
				modelKey: "model-a", providerModelKey: "model-a", displayName: "Model A", channelLabel: "测试",
				capability: "image", protocol: model.ChannelInterfaceOpenAIImage, billingMode: "fixed_request", unitPrice: 100_000,
				tiers:  []preChannelTier{{resolution: "*", billingMode: "fixed_request", unitPrice: 100_000, costConfigured: true, costUnitPrice: 100_000}},
				limits: &preChannelLimits{ratios: []string{"1:1"}, defaultRatio: "1:1", resolutions: []string{"1080p"}, defaultResolution: "1080p", maxImages: 1},
			},
			{
				modelKey: "model-b", providerModelKey: "model-b", displayName: "Model B", channelLabel: "测试",
				capability: "image", protocol: model.ChannelInterfaceOpenAIImage, billingMode: "fixed_request", unitPrice: 200_000,
				tiers:  []preChannelTier{{resolution: "*", billingMode: "fixed_request", unitPrice: 200_000, costConfigured: true, costUnitPrice: 200_000}},
				limits: &preChannelLimits{ratios: []string{"1:1"}, defaultRatio: "1:1", resolutions: []string{"1080p"}, defaultResolution: "1080p", maxImages: 1},
			},
		},
	}}
	if err := svc.syncPreconfiguredSystemChannels(customV1); err != nil {
		t.Fatalf("customV1 sync error = %v", err)
	}
	var customCh model.ModelChannel
	if err := db.First(&customCh, "base_url = ?", "https://custom-hash.example.invalid").Error; err != nil {
		t.Fatal(err)
	}
	modelB, err := svc.repo.ChannelModelByKeyIncludingDisabled(customCh.ID, "model-b")
	if err != nil {
		t.Fatal(err)
	}
	modelBCfg, _ := DecodeModelCapabilityConfig(modelB.CapabilityConfigJSON)
	enabled := true
	if _, err := svc.SaveAdminChannelModel(admin, customCh.ID, modelB.ID, ChannelModelRequest{
		ExpectedUpdatedAt: modelB.UpdatedAt, ExpectedPriceVersion: modelB.PriceVersion,
		ModelKey: "model-b", ProviderModelKey: "model-b", DisplayName: "Model B", ChannelLabel: "测试",
		Capability: "image", Protocol: string(model.ChannelInterfaceOpenAIImage), CapabilityConfig: modelBCfg, Enabled: &enabled,
		PriceTiers: []ChannelModelPriceTierRequest{{
			Resolution: "*", BillingMode: "fixed_request", UnitPriceMicrocredits: 250_000,
			CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 200_000}, PriceConfigured: true, Enabled: &enabled,
		}},
	}); err != nil {
		t.Fatalf("admin edit model-b error = %v", err)
	}

	customV2 := []preConfiguredChannel{{
		name:    "自定义测试渠道",
		baseURL: "https://custom-hash.example.invalid",
		models: []preChannelModel{
			{
				modelKey: "model-a", providerModelKey: "model-a", displayName: "Model A v2", channelLabel: "测试",
				capability: "image", protocol: model.ChannelInterfaceOpenAIImage, billingMode: "fixed_request", unitPrice: 120_000,
				tiers:  []preChannelTier{{resolution: "*", billingMode: "fixed_request", unitPrice: 120_000, costConfigured: true, costUnitPrice: 120_000}},
				limits: &preChannelLimits{ratios: []string{"1:1"}, defaultRatio: "1:1", resolutions: []string{"1080p"}, defaultResolution: "1080p", maxImages: 1},
			},
			customV1[0].models[1],
		},
	}}
	if err := svc.syncPreconfiguredSystemChannels(customV2); err != nil {
		t.Fatalf("customV2 sync error = %v", err)
	}
	gotA, err := svc.repo.ChannelModelByKeyIncludingDisabled(customCh.ID, "model-a")
	if err != nil {
		t.Fatal(err)
	}
	if gotA.UnitPriceMicrocredits != 120_000 || gotA.DisplayName != "Model A v2" || gotA.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 120_000 {
		t.Fatalf("changed preset model-a was not updated: %+v", gotA)
	}
	gotB, err := svc.repo.ChannelModelByKeyIncludingDisabled(customCh.ID, "model-b")
	if err != nil {
		t.Fatal(err)
	}
	if gotB.UnitPriceMicrocredits != 250_000 || gotB.PriceTiers[0].UnitPriceMicrocredits != 250_000 {
		t.Fatalf("unchanged preset model-b lost admin edit: unit=%d tiers=%+v", gotB.UnitPriceMicrocredits, gotB.PriceTiers)
	}
}

func TestEnsurePreconfiguredSystemChannelsDisablesInUseRetiredModel(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	ch := model.ModelChannel{ID: "CHANNEL_IN_USE", Scope: model.ChannelScopeSystem, Enabled: true, Name: "喵呜渠道", BaseURL: "https://api.miaowuai.store", APIFormat: "openai", ModelsJSON: `["nano-banana-3"]`}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	retired := model.ChannelModel{ID: "MODEL_IN_USE", ChannelID: ch.ID, ModelKey: "nano-banana-3", ProviderModelKey: "nano-banana-3", DisplayName: "Nano Banana 3", Capability: "image", Protocol: "miaowu-images", BillingMode: "fixed_request", Enabled: true, PriceConfigured: true, PriceVersion: 1}
	if err := db.Create(&retired).Error; err != nil {
		t.Fatal(err)
	}
	lm := model.LogicalModel{ID: "LM_1", Code: "lm-1", Name: "LM 1", Capability: "image", Enabled: true, ActiveRevisionID: "REV_1", PricePolicy: "channel", BillingMode: "fixed_request"}
	rev := model.LogicalModelRevision{ID: "REV_1", LogicalModelID: lm.ID, Version: 1}
	route := model.LogicalModelRoute{ID: "ROUTE_1", LogicalModelRevisionID: rev.ID, ChannelModelID: retired.ID, Enabled: true, Weight: 1}
	if err := db.Create(&lm).Error; err != nil || db.Create(&rev).Error != nil || db.Create(&route).Error != nil {
		t.Fatal("failed to seed active logical route")
	}

	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("EnsureSystemChannelModels() should disable rather than fail on in-use retired model: %v", err)
	}
	var updated model.ChannelModel
	if err := db.First(&updated, "id = ?", retired.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.Enabled {
		t.Fatalf("in-use retired model should be disabled")
	}
}

func TestMiaowuPresetRetiresModelsAndPreservesKeptHashes(t *testing.T) {
	var miaowu preConfiguredChannel
	for _, ch := range defaultPreconfiguredSystemChannels() {
		if ch.baseURL == "https://api.miaowuai.store" {
			miaowu = ch
			break
		}
	}
	if miaowu.baseURL == "" {
		t.Fatal("miaowu preset channel not found")
	}

	retiredSet := make(map[string]bool, len(miaowu.retiredModels))
	for _, key := range miaowu.retiredModels {
		retiredSet[key] = true
	}
	activeSet := make(map[string]preChannelModel, len(miaowu.models))
	for _, m := range miaowu.models {
		activeSet[m.modelKey] = m
	}

	targetRetired := []string{
		"gpt-image-2.5-sunburst",
		"doubao-seedance-2.0-fast",
		"seedance-2.0-fast",
		"seedance-2.0-fast-slow",
		"seedance-2.0-fast-deal",
		"seedance-2.5-pro",
		"seedance-2.5-deal",
		"seedance-2.6-deal-T",
	}
	for _, key := range targetRetired {
		if !retiredSet[key] {
			t.Fatalf("model %q must be in miaowu retiredModels", key)
		}
		if _, active := activeSet[key]; active {
			t.Fatalf("retired model %q must not be in miaowu active models", key)
		}
	}
	if len(miaowu.models) != 10 {
		t.Fatalf("miaowu active models = %d, want 10", len(miaowu.models))
	}

	// Simulate an existing instance where all kept models already synced with their preset hashes
	// and an admin manually repriced GPT-image-2; adding GPT Image 2.6 Flare must leave kept
	// models' price_version, updated_at, and manual prices untouched.
	svc, _ := newChannelModelTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}

	previousModels := make([]preChannelModel, 0, len(miaowu.models)-1)
	for _, m := range miaowu.models {
		if m.modelKey == "GPT Image 2.6 Flare" {
			continue
		}
		previousModels = append(previousModels, m)
	}
	beforePreset := miaowu
	beforePreset.models = previousModels
	if err := svc.syncPreconfiguredSystemChannels([]preConfiguredChannel{beforePreset}); err != nil {
		t.Fatalf("beforePreset sync error = %v", err)
	}

	channels, err := svc.repo.SystemChannels(true)
	if err != nil {
		t.Fatal(err)
	}
	miaowuCh := channels[0]

	gptImage2Before, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuCh.ID, "GPT-image-2")
	if err != nil {
		t.Fatal(err)
	}
	manualSale := int64(68_000)
	if _, err := svc.RepriceAdminChannelModels(admin, miaowuCh.ID, []ChannelModelRepriceRequest{{
		ModelID:      gptImage2Before.ID,
		PriceVersion: gptImage2Before.PriceVersion,
		PriceTiers: []ChannelModelTierRepriceRequest{{
			ID:           gptImage2Before.PriceTiers[0].ID,
			PriceVersion: gptImage2Before.PriceTiers[0].PriceVersion,
			Prices:       map[string]*int64{"unitPriceMicrocredits": &manualSale},
		}},
	}}); err != nil {
		t.Fatalf("RepriceAdminChannelModels() error = %v", err)
	}
	gptImage2Edited, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuCh.ID, "GPT-image-2")
	if err != nil {
		t.Fatal(err)
	}
	deal26Before, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuCh.ID, "seedance-2.6-deal")
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.syncPreconfiguredSystemChannels([]preConfiguredChannel{miaowu}); err != nil {
		t.Fatalf("upgrade sync error = %v", err)
	}

	gptImage2After, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuCh.ID, "GPT-image-2")
	if err != nil {
		t.Fatal(err)
	}
	if gptImage2After.PriceVersion != gptImage2Edited.PriceVersion || !gptImage2After.UpdatedAt.Equal(gptImage2Edited.UpdatedAt) || gptImage2After.UnitPriceMicrocredits != manualSale {
		t.Fatalf("GPT-image-2 changed during Flare addition: before(ver=%d,at=%v,unit=%d) after(ver=%d,at=%v,unit=%d)",
			gptImage2Edited.PriceVersion, gptImage2Edited.UpdatedAt, gptImage2Edited.UnitPriceMicrocredits,
			gptImage2After.PriceVersion, gptImage2After.UpdatedAt, gptImage2After.UnitPriceMicrocredits)
	}
	deal26After, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuCh.ID, "seedance-2.6-deal")
	if err != nil {
		t.Fatal(err)
	}
	if deal26After.PriceVersion != deal26Before.PriceVersion || !deal26After.UpdatedAt.Equal(deal26Before.UpdatedAt) {
		t.Fatalf("seedance-2.6-deal changed during Flare addition: before(ver=%d,at=%v) after(ver=%d,at=%v)",
			deal26Before.PriceVersion, deal26Before.UpdatedAt, deal26After.PriceVersion, deal26After.UpdatedAt)
	}

	flare, err := svc.repo.ChannelModelByKeyIncludingDisabled(miaowuCh.ID, "GPT Image 2.6 Flare")
	if err != nil {
		t.Fatalf("GPT Image 2.6 Flare not created on upgrade: %v", err)
	}
	if flare.UnitPriceMicrocredits != 40_000 || !flare.PriceTiers[0].CostPricing.Configured || flare.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 40_000 {
		t.Fatalf("GPT Image 2.6 Flare upgrade pricing = %+v", flare.PriceTiers)
	}
}

func TestMiaowuSpacedModelIDCompatibility(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion": "yingce.plugin/v2",
		"id": "miaowu-images",
		"version": "1.0.0",
		"name": "Miaowu Images",
		"author": "Test",
		"documentation": "# Test",
		"contributes": {
			"providers": [{
				"id": "miaowu-images",
				"label": "Miaowu Images",
				"capabilities": ["image"],
				"scopes": ["canvas"],
				"create": {
					"method": "POST",
					"path": "/v1/images",
					"contentType": "application/json",
					"body": {
						"model": {"$ref": "request.model"},
						"prompt": {"$ref": "request.prompt"},
						"ratio": {"$ref": "request.aspectRatio"},
						"resolution": {"$ref": "request.resolution"}
					}
				},
				"response": {
					"taskIdPaths": ["id"]
				}
			}]
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}

	svc, db := newChannelModelTestService(t)
	svc.pluginRuntime = &pluginRuntime{registry: registry}
	if err := db.AutoMigrate(&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("EnsureSystemChannelModels() error = %v", err)
	}

	channels, err := svc.repo.SystemChannels(true)
	if err != nil {
		t.Fatal(err)
	}
	var miaowuCh model.ModelChannel
	for _, ch := range channels {
		if ch.BaseURL == "https://api.miaowuai.store" {
			miaowuCh = ch
			break
		}
	}
	if miaowuCh.ID == "" {
		t.Fatal("miaowu channel not found")
	}

	const spacedID = "GPT Image 2.6 Flare"
	modelKey, providerModelKey, capability, proto, err := normalizeChannelModelContractWithRegistry(registry, &miaowuCh, ChannelModelRequest{
		ModelKey:   "  " + spacedID + "  ",
		Capability: "image",
		Protocol:   "miaowu-images",
	})
	if err != nil {
		t.Fatalf("normalizeChannelModelContractWithRegistry() error = %v", err)
	}
	if modelKey != spacedID || providerModelKey != spacedID || capability != "image" || proto != "miaowu-images" {
		t.Fatalf("normalized contract = %q, %q, %q, %q", modelKey, providerModelKey, capability, proto)
	}

	cm, err := svc.SystemChannelModel(miaowuCh.ID, spacedID)
	if err != nil || cm.ModelKey != spacedID {
		t.Fatalf("SystemChannelModel(%q) = %+v, err=%v", spacedID, cm, err)
	}

	quote, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{
		ChannelID: miaowuCh.ID,
		ModelKey:  spacedID,
		Intent: ModelRequestIntent{
			Capability: "image",
			Options:    map[string]any{"size": "16:9", "imageResolution": "1080p"},
		},
	})
	if err != nil {
		t.Fatalf("QuoteChannelModel(1080p) error = %v", err)
	}
	if quote.BillingMode != "fixed_request" || quote.Quantity != 1 || quote.AmountMicrocredits != 40_000 {
		t.Fatalf("QuoteChannelModel(1080p) = %+v, want fixed_request qty=1 amount=40000", quote)
	}

	if _, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{
		ChannelID: miaowuCh.ID,
		ModelKey:  spacedID,
		Intent: ModelRequestIntent{
			Capability: "image",
			Options:    map[string]any{"size": "16:9", "imageResolution": "2K"},
		},
	}); err == nil {
		t.Fatal("QuoteChannelModel(2K) should fail while only 1080p is enabled")
	}

	var receivedModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		receivedModel, _ = body["model"].(string)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"img-task-1"}`))
	}))
	defer server.Close()

	input := quoteInput(ModelRequestIntent{
		Capability: "image",
		Options:    map[string]any{"size": "21:9", "imageResolution": "1080p"},
	}, spacedID)
	input["config"].(map[string]any)["channelId"] = miaowuCh.ID
	resolved, err := svc.resolveSystemChannelModelSelection(testGroupAccess(svc), input, "canvas_image", "")
	if err != nil {
		t.Fatalf("resolveSystemChannelModelSelection() error = %v", err)
	}
	cfgMap := resolved["config"].(map[string]any)
	spec, err := adapter.BuildCreate(context.Background(), protocol.RequestContext{
		BaseURL: server.URL,
		Request: protocolRequestFromInput(canvasGenerationInput{
			Mode:   "image",
			Prompt: "A cat on a windowsill",
			Config: providerConfig{
				InterfaceType:   stringValue(cfgMap["interfaceType"]),
				BaseURL:         server.URL,
				Model:           stringValue(cfgMap["providerModelKey"]),
				Size:            stringValue(cfgMap["size"]),
				ImageResolution: stringValue(cfgMap["imageResolution"]),
			},
		}),
	})
	if err != nil {
		t.Fatalf("BuildCreate() error = %v", err)
	}
	if _, err := executeProtocolRequest(context.Background(), providerConfig{BaseURL: server.URL, APIKey: "sk-test"}, spec); err != nil {
		t.Fatalf("executeProtocolRequest() error = %v", err)
	}
	if receivedModel != spacedID {
		t.Fatalf("upstream received model = %q, want %q", receivedModel, spacedID)
	}
}

func TestEnsurePreconfiguredAutoDLChannelAndMinimaxH3Billing(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	if err := db.AutoMigrate(&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("EnsureSystemChannelModels() error = %v", err)
	}

	channels, err := svc.repo.SystemChannels(true)
	if err != nil {
		t.Fatal(err)
	}
	var autodlCh model.ModelChannel
	for _, ch := range channels {
		if ch.BaseURL == "https://autodl.art" {
			autodlCh = ch
			break
		}
	}
	if autodlCh.ID == "" {
		t.Fatal("AutoDL preset channel not found")
	}
	if autodlCh.APIKey != "" {
		t.Fatalf("AutoDL preset channel must never hardcode apiKey, got len=%d", len(autodlCh.APIKey))
	}

	cm, err := svc.repo.ChannelModelByKeyIncludingDisabled(autodlCh.ID, "minimax_h3_adl_int8")
	if err != nil {
		t.Fatalf("minimax_h3_adl_int8 missing: %v", err)
	}
	if cm.Protocol != "autodl-comfyui" || cm.ProviderModelKey != "minimax_h3_adl_int8" || cm.BillingMode != "per_second" {
		t.Fatalf("unexpected model identity/billing: %+v", cm)
	}
	cfg, err := DecodeModelCapabilityConfig(cm.CapabilityConfigJSON)
	if err != nil || cfg == nil || cfg.Video == nil {
		t.Fatalf("decode capability failed: %v", err)
	}
	wantRes := []string{"480p竖", "768p竖", "480p横", "768p横", "480p(1:1)", "768p(1:1)"}
	if !reflect.DeepEqual(cfg.Video.Resolutions, wantRes) || cfg.Video.DefaultResolution != "768p竖" {
		t.Fatalf("resolutions = %v default=%q", cfg.Video.Resolutions, cfg.Video.DefaultResolution)
	}
	if cfg.Video.References.MinImages != 1 || cfg.Video.References.MaxImages != 9 || cfg.Video.References.MaxAudios != 3 || cfg.Video.References.PromptMaxChars != 15000 {
		t.Fatalf("references = %+v", cfg.Video.References)
	}
	if cfg.Video.Duration.Min != 1 || cfg.Video.Duration.Max != 15 || cfg.Video.Duration.Default != 5 {
		t.Fatalf("duration = %+v", cfg.Video.Duration)
	}
	if len(cm.PriceTiers) != 6 {
		t.Fatalf("tiers count = %d, want 6", len(cm.PriceTiers))
	}
	for _, tier := range cm.PriceTiers {
		wantPrice := int64(50_000)
		if strings.HasPrefix(tier.Resolution, "480p") {
			wantPrice = 40_000
		}
		if tier.BillingMode != "per_second" || tier.UnitPriceMicrocredits != wantPrice || !tier.CostPricing.Configured || tier.CostPricing.UnitPriceMicrocredits != wantPrice {
			t.Fatalf("tier %q pricing mismatch: %+v", tier.Resolution, tier)
		}
	}

	// Verify quotes for 480p* 2s = 80_000 (0.08 credits) and 768p* 5s = 250_000 (0.25 credits).
	for _, res := range []string{"480p竖", "480p横", "480p(1:1)"} {
		quote, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{
			ChannelID: autodlCh.ID,
			ModelKey:  "minimax_h3_adl_int8",
			Intent:    ModelRequestIntent{Capability: "video", Inputs: map[string]int{"image": 1}, Options: map[string]any{"vquality": res, "videoSeconds": 2}},
		})
		if err != nil {
			t.Fatalf("QuoteChannelModel(%s, 2s) error = %v", res, err)
		}
		if quote.AmountMicrocredits != 80_000 {
			t.Fatalf("QuoteChannelModel(%s, 2s) = %d, want 80_000", res, quote.AmountMicrocredits)
		}
	}
	for _, res := range []string{"768p竖", "768p横", "768p(1:1)"} {
		quote, err := svc.QuoteChannelModel(testGroupUserID(svc), ChannelModelQuoteRequest{
			ChannelID: autodlCh.ID,
			ModelKey:  "minimax_h3_adl_int8",
			Intent:    ModelRequestIntent{Capability: "video", Inputs: map[string]int{"image": 1}, Options: map[string]any{"vquality": res, "videoSeconds": 5}},
		})
		if err != nil {
			t.Fatalf("QuoteChannelModel(%s, 5s) error = %v", res, err)
		}
		if quote.AmountMicrocredits != 250_000 {
			t.Fatalf("QuoteChannelModel(%s, 5s) = %d, want 250_000", res, quote.AmountMicrocredits)
		}
	}

	// Validation: 0 images rejected, 1 image accepted, seed validation & injection into ProviderOptions.
	if err := validateVideoTask(cfg.Video, canvasGenerationInput{
		Mode:   "video",
		Prompt: "no image",
		Config: providerConfig{InterfaceType: "autodl-comfyui", Model: "minimax_h3_adl_int8", VQuality: "480p竖", VideoSeconds: "2"},
	}); err == nil || !strings.Contains(err.Error(), "至少需要 1 张参考图") {
		t.Fatalf("expected minImages=1 error, got %v", err)
	}
	if err := validateVideoTask(cfg.Video, canvasGenerationInput{
		Mode:            "video",
		Prompt:          "invalid seed",
		ReferenceImages: []providerMedia{{URL: "https://cdn.example/ref.png"}},
		Config:          providerConfig{InterfaceType: "autodl-comfyui", Model: "minimax_h3_adl_int8", VQuality: "480p竖", VideoSeconds: "2", VideoSeed: "abc"},
	}); err == nil || !strings.Contains(err.Error(), "随机种子") {
		t.Fatalf("expected invalid seed error, got %v", err)
	}
	validInput := canvasGenerationInput{
		Mode:            "video",
		Prompt:          "valid request",
		ReferenceImages: []providerMedia{{URL: "https://cdn.example/ref.png"}},
		ReferenceAudios: []providerMedia{{URL: "https://cdn.example/a.mp3"}},
		Config:          providerConfig{InterfaceType: "autodl-comfyui", Model: "minimax_h3_adl_int8", VQuality: "768p(1:1)", VideoSeconds: "5", VideoSeed: "12345"},
	}
	if err := validateVideoTask(cfg.Video, validInput); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	req := protocolRequestFromInput(validInput)
	if got := req.ProviderOptions["autodl-comfyui"]["seed"]; got != int64(12345) {
		t.Fatalf("providerOptions seed = %#v, want int64(12345)", got)
	}

	// Admin repricing survives restart when preset hash hasn't changed.
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	newPrice := int64(45_000)
	tierReqs := make([]ChannelModelTierRepriceRequest, len(cm.PriceTiers))
	for i, tier := range cm.PriceTiers {
		price := tier.UnitPriceMicrocredits
		if i == 0 {
			price = newPrice
		}
		tierReqs[i] = ChannelModelTierRepriceRequest{
			ID:           tier.ID,
			PriceVersion: tier.PriceVersion,
			Prices:       map[string]*int64{"unitPriceMicrocredits": &price},
		}
	}
	if _, err := svc.RepriceAdminChannelModels(admin, autodlCh.ID, []ChannelModelRepriceRequest{{
		ModelID:      cm.ID,
		PriceVersion: cm.PriceVersion,
		PriceTiers:   tierReqs,
	}}); err != nil {
		t.Fatalf("RepriceAdminChannelModels() error = %v", err)
	}
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("restart EnsureSystemChannelModels() error = %v", err)
	}
	after, err := svc.repo.ChannelModelByKeyIncludingDisabled(autodlCh.ID, "minimax_h3_adl_int8")
	if err != nil {
		t.Fatal(err)
	}
	if after.PriceTiers[0].UnitPriceMicrocredits != newPrice {
		t.Fatalf("admin price overwritten on restart: got %d, want %d", after.PriceTiers[0].UnitPriceMicrocredits, newPrice)
	}
}
