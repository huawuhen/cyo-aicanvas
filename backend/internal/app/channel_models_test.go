package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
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
		ModelsJSON: `["gpt-image-2.5-sunburst","midjourney-mj-v8.2","nano-banana-3","seedance-2.5-flash","seedance-2.6-deal"]`,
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

	for _, retired := range []string{"gpt-image-2.5-sunburst", "midjourney-mj-v8.2", "nano-banana-3"} {
		if _, exists := byKey[retired]; exists {
			t.Fatalf("retired model %q should have been deleted", retired)
		}
	}
	if len(byKey) != 15 {
		t.Fatalf("miaowu channel model count = %d, want 15 (1 image + 14 video)", len(byKey))
	}

	gptImage2, ok := byKey["GPT-image-2"]
	if !ok {
		t.Fatalf("GPT-image-2 missing from miaowu channel")
	}
	if gptImage2.BillingMode != "fixed_request" || gptImage2.UnitPriceMicrocredits != 50_000 || len(gptImage2.PriceTiers) != 1 || gptImage2.PriceTiers[0].UnitPriceMicrocredits != 50_000 {
		t.Fatalf("GPT-image-2 pricing = mode:%s unit:%d tiers:%+v", gptImage2.BillingMode, gptImage2.UnitPriceMicrocredits, gptImage2.PriceTiers)
	}
	imgCfg, err := DecodeModelCapabilityConfig(gptImage2.CapabilityConfigJSON)
	if err != nil || imgCfg == nil || imgCfg.Image == nil {
		t.Fatalf("GPT-image-2 capability decode error = %v", err)
	}
	if imgCfg.Image.Resolution.Default != "1080p" || len(imgCfg.Image.Size.Values) != 5 || imgCfg.Image.References.MaxImages != 5 {
		t.Fatalf("GPT-image-2 capability = %+v", imgCfg.Image)
	}

	flash := byKey["seedance-2.5-flash"]
	flashCfg, err := DecodeModelCapabilityConfig(flash.CapabilityConfigJSON)
	if err != nil || flashCfg == nil || flashCfg.Video == nil || len(flashCfg.Video.Resolutions) != 2 {
		t.Fatalf("seedance-2.5-flash resolutions = %+v, err=%v", flashCfg, err)
	}
	if len(flash.PriceTiers) != 2 {
		t.Fatalf("seedance-2.5-flash tiers = %d, want 2", len(flash.PriceTiers))
	}
	if tier := channelModelPriceTierForIntent(flash, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "480p"}}); tier == nil || tier.UnitPriceMicrocredits != 4_500_000 {
		t.Fatalf("seedance-2.5-flash 480p tier = %+v, want 4_500_000", tier)
	}
	if tier := channelModelPriceTierForIntent(flash, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p"}}); tier == nil || tier.UnitPriceMicrocredits != 3_000_000 {
		t.Fatalf("seedance-2.5-flash 720p tier = %+v, want 3_000_000", tier)
	}

	deal26 := byKey["seedance-2.6-deal"]
	if !deal26.ReferenceVideoBilling || deal26.BillingMode != "per_second" || len(deal26.PriceTiers) != 3 {
		t.Fatalf("seedance-2.6-deal = ref:%v mode:%s tiers:%d", deal26.ReferenceVideoBilling, deal26.BillingMode, len(deal26.PriceTiers))
	}
	if tier := channelModelPriceTierForIntent(deal26, ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "4K"}}); tier == nil || tier.UnitPriceMicrocredits != 3_000_000 || tier.ReferenceVideoUnitPriceMicrocredits != 3_000_000 {
		t.Fatalf("seedance-2.6-deal 4K tier = %+v, want 3_000_000", tier)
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
