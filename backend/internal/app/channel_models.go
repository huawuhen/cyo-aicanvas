package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

type ChannelModelRequest struct {
	ExpectedUpdatedAt                time.Time               `json:"expectedUpdatedAt,omitempty"`
	ExpectedPriceVersion             int64                   `json:"expectedPriceVersion,omitempty"`
	ProtocolSelectionExplicit        *bool                   `json:"protocolSelectionExplicit,omitempty"`
	ModelKey                         string                  `json:"modelKey"`
	ProviderModelKey                 string                  `json:"providerModelKey"`
	DisplayName                      string                  `json:"displayName"`
	ChannelLabel                     string                  `json:"channelLabel"`
	Tags                             []model.ChannelModelTag `json:"tags"`
	Description                      string                  `json:"description"`
	Icon                             string                  `json:"icon"`
	Capability                       string                  `json:"capability"`
	Protocol                         string                  `json:"protocol"`
	ProtocolRelease                  string                  `json:"protocolRelease,omitempty"`
	BillingMode                      string                  `json:"billingMode"`
	UnitPriceMicrocredits            int64                   `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64                   `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64                   `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64                   `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64                   `json:"cacheWriteTokenPriceMicrocredits"`
	PriceConfigured                  bool                    `json:"priceConfigured"`
	// PriceCurrency 为空指针表示保留已有计价货币（新建时为积分）；取值 credits / USD / CNY。
	PriceCurrency    *string                        `json:"priceCurrency"`
	Enabled          *bool                          `json:"enabled"`
	CapabilityConfig *ModelCapabilityConfig         `json:"capabilityConfig"`
	PriceTiers       []ChannelModelPriceTierRequest `json:"priceTiers"`
	// ReferenceVideoBilling 为空指针表示保留已有设置（新建时关闭）；仅视频模型可开启。
	ReferenceVideoBilling *bool `json:"referenceVideoBilling"`
}

const maxAdminChannelModelBatchDeleteCount = 100

// ChannelModelPriceTierRequest 是系统渠道内某个规格的上游 SKU 与结算价格。
// Resolution="*"、VideoSeconds=0 分别表示任意分辨率和任意时长。
type ChannelModelPriceTierRequest struct {
	ImagePricing *model.ImagePricing     `json:"imagePricing,omitempty"`
	CostPricing  model.CreditCostPricing `json:"costPricing"`
	// Selector 是 SKU 的规范匹配条件。支持 operation、quality、size、vquality、videoSeconds、imageCount、videoGenerateAudio；
	// operation 可区分文生/图生/视频生，避免同一分辨率下错误复用价格。
	Selector                         map[string]string `json:"selector"`
	Resolution                       string            `json:"resolution"`
	VideoSeconds                     int               `json:"videoSeconds"`
	ProviderModelKey                 string            `json:"providerModelKey"`
	BillingMode                      string            `json:"billingMode"`
	UnitPriceMicrocredits            int64             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64             `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64             `json:"cacheWriteTokenPriceMicrocredits"`
	// TokenPriceRules 只用于文本 Token 档：按东八区时段与真实输入 Token 区间覆盖基础单价。
	TokenPriceRulesEnabled bool                   `json:"tokenPriceRulesEnabled"`
	TokenPriceRules        []model.TokenPriceRule `json:"tokenPriceRules"`
	// 带参考视频的价格，仅在模型开启参考视频计费时使用：按秒档用 Unit，Token 档用 OutputToken。
	ReferenceVideoUnitPriceMicrocredits        int64 `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64 `json:"referenceVideoOutputTokenPriceMicrocredits"`
	PriceConfigured                            bool  `json:"priceConfigured"`
	Enabled                                    *bool `json:"enabled"`
}

// AdminChannelModelFetchResult 是管理员从上游拉目录后的汇总：models 为去重后的标识，added 为本次新建条数。
type AdminChannelModelFetchResult struct {
	Models []string `json:"models"`
	Added  int64    `json:"added"`
}

type AdminChannelModelImportRequest struct {
	Models []string `json:"models"`
}

type AdminChannelModelTestResult struct {
	DurationMs int64 `json:"durationMs"`
}

func (s *Service) EnsureSystemChannelModels() error {
	if err := s.ensurePreconfiguredSystemChannels(); err != nil {
		return err
	}
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return err
	}
	for index := range channels {
		items, err := s.repo.ChannelModels(channels[index].ID, true)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			if err := s.syncInitialChannelModels(&channels[index], channelModelNames(channels[index])); err != nil {
				return err
			}
		}
	}
	return nil
}

const preconfiguredChannelModelHashesKey = "preconfigured_channel_model_hashes"

type preChannelLimits struct {
	durationMin, durationMax, durationDefault int
	ratios, resolutions                       []string
	defaultRatio, defaultResolution           string
	maxImages, maxVideos, maxAudios           int
}

type preChannelTier struct {
	resolution                  string
	billingMode                 string
	unitPrice                   int64
	referenceVideoUnitPrice     int64
	costConfigured              bool
	costUnitPrice               int64
	costReferenceVideoUnitPrice int64
}

type preChannelModel struct {
	modelKey              string
	providerModelKey      string
	displayName           string
	channelLabel          string
	capability            string
	protocol              model.ChannelInterfaceType
	billingMode           string
	unitPrice             int64
	inputTokenPrice       int64
	outputTokenPrice      int64
	referenceVideoBilling bool
	tiers                 []preChannelTier
	// limits 为可选的逐模型能力参数；为空时沿用上游协议默认值或官方预设。
	limits *preChannelLimits
}

type preConfiguredChannel struct {
	name          string
	baseURL       string
	apiKey        string
	retiredModels []string
	models        []preChannelModel
}

func preconfiguredChannelModelCapabilityConfig(m preChannelModel) *ModelCapabilityConfig {
	c := m.limits
	if c == nil {
		return nil
	}
	if m.capability == "video" {
		operations := []string{"text_to_video", "image_to_video"}
		if c.maxVideos > 0 || c.maxImages > 2 {
			operations = append(operations, "reference_to_video")
		}
		if c.maxAudios > 0 {
			operations = append(operations, "audio_to_video")
		}
		return &ModelCapabilityConfig{Version: 1, Video: &VideoCapabilityConfig{
			References: VideoReferenceConfig{
				PromptMaxChars: DefaultVideoPromptMaxChars, MaxImages: c.maxImages, MaxImageBytes: 30 * 1024 * 1024,
				MaxVideos: c.maxVideos, MaxVideoBytes: 200 * 1024 * 1024, MaxAudios: c.maxAudios, MaxAudioBytes: 15 * 1024 * 1024,
			},
			Duration:          VideoDurationConfig{Selection: "range", Min: c.durationMin, Max: c.durationMax, Step: 1, Default: c.durationDefault},
			Ratios:            c.ratios,
			DefaultRatio:      c.defaultRatio,
			Resolutions:       c.resolutions,
			DefaultResolution: c.defaultResolution,
			Operations:        operations,
			DefaultOperation:  "text_to_video",
		}}
	}
	return &ModelCapabilityConfig{Version: 1, Image: &ImageCapabilityConfig{
		References: ImageReferenceConfig{PromptMaxChars: 32000, MaxImages: c.maxImages, MaxImageBytes: 30 * 1024 * 1024},
		Size:       ImageSizeConfig{Parameter: "aspect_ratio", Values: c.ratios, Default: c.defaultRatio},
		Resolution: ImageResolutionConfig{Supported: true, Values: c.resolutions, Default: c.defaultResolution},
		MaxOutputs: 1,
	}}
}

func preconfiguredModelPresetKey(baseURL, modelKey string) string {
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") + "::" + strings.TrimSpace(modelKey)
}

func preconfiguredModelPresetHash(m preChannelModel) string {
	type tierSnapshot struct {
		Resolution                  string `json:"resolution"`
		BillingMode                 string `json:"billingMode"`
		UnitPrice                   int64  `json:"unitPrice"`
		ReferenceVideoUnitPrice     int64  `json:"referenceVideoUnitPrice,omitempty"`
		CostConfigured              bool   `json:"costConfigured,omitempty"`
		CostUnitPrice               int64  `json:"costUnitPrice,omitempty"`
		CostReferenceVideoUnitPrice int64  `json:"costReferenceVideoUnitPrice,omitempty"`
	}
	type limitsSnapshot struct {
		DurationMin       int      `json:"durationMin,omitempty"`
		DurationMax       int      `json:"durationMax,omitempty"`
		DurationDefault   int      `json:"durationDefault,omitempty"`
		Ratios            []string `json:"ratios,omitempty"`
		Resolutions       []string `json:"resolutions,omitempty"`
		DefaultRatio      string   `json:"defaultRatio,omitempty"`
		DefaultResolution string   `json:"defaultResolution,omitempty"`
		MaxImages         int      `json:"maxImages,omitempty"`
		MaxVideos         int      `json:"maxVideos,omitempty"`
		MaxAudios         int      `json:"maxAudios,omitempty"`
	}
	type modelSnapshot struct {
		ModelKey              string          `json:"modelKey"`
		ProviderModelKey      string          `json:"providerModelKey"`
		DisplayName           string          `json:"displayName"`
		ChannelLabel          string          `json:"channelLabel"`
		Capability            string          `json:"capability"`
		Protocol              string          `json:"protocol"`
		BillingMode           string          `json:"billingMode"`
		UnitPrice             int64           `json:"unitPrice"`
		InputTokenPrice       int64           `json:"inputTokenPrice,omitempty"`
		OutputTokenPrice      int64           `json:"outputTokenPrice,omitempty"`
		ReferenceVideoBilling bool            `json:"referenceVideoBilling,omitempty"`
		Tiers                 []tierSnapshot  `json:"tiers,omitempty"`
		Limits                *limitsSnapshot `json:"limits,omitempty"`
	}
	snap := modelSnapshot{
		ModelKey:              m.modelKey,
		ProviderModelKey:      m.providerModelKey,
		DisplayName:           m.displayName,
		ChannelLabel:          m.channelLabel,
		Capability:            m.capability,
		Protocol:              string(m.protocol),
		BillingMode:           m.billingMode,
		UnitPrice:             m.unitPrice,
		InputTokenPrice:       m.inputTokenPrice,
		OutputTokenPrice:      m.outputTokenPrice,
		ReferenceVideoBilling: m.referenceVideoBilling,
	}
	if len(m.tiers) > 0 {
		snap.Tiers = make([]tierSnapshot, len(m.tiers))
		for i, pt := range m.tiers {
			snap.Tiers[i] = tierSnapshot{
				Resolution:                  pt.resolution,
				BillingMode:                 pt.billingMode,
				UnitPrice:                   pt.unitPrice,
				ReferenceVideoUnitPrice:     pt.referenceVideoUnitPrice,
				CostConfigured:              pt.costConfigured,
				CostUnitPrice:               pt.costUnitPrice,
				CostReferenceVideoUnitPrice: pt.costReferenceVideoUnitPrice,
			}
		}
	}
	if m.limits != nil {
		snap.Limits = &limitsSnapshot{
			DurationMin:       m.limits.durationMin,
			DurationMax:       m.limits.durationMax,
			DurationDefault:   m.limits.durationDefault,
			Ratios:            m.limits.ratios,
			Resolutions:       m.limits.resolutions,
			DefaultRatio:      m.limits.defaultRatio,
			DefaultResolution: m.limits.defaultResolution,
			MaxImages:         m.limits.maxImages,
			MaxVideos:         m.limits.maxVideos,
			MaxAudios:         m.limits.maxAudios,
		}
	}
	encoded, _ := json.Marshal(snap)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func defaultPreconfiguredSystemChannels() []preConfiguredChannel {
	// 喵呜价格即为平台采购成本，默认成本价与售价 1:1 对齐（1 元 = 1 积分 = 1_000_000 微积分，加价 0）。
	miaowuTier := func(resolution, billingMode string, price, refPrice int64) preChannelTier {
		return preChannelTier{
			resolution:                  resolution,
			billingMode:                 billingMode,
			unitPrice:                   price,
			referenceVideoUnitPrice:     refPrice,
			costConfigured:              true,
			costUnitPrice:               price,
			costReferenceVideoUnitPrice: refPrice,
		}
	}

	return []preConfiguredChannel{
		// 阿里百炼专属业务空间走 OpenAI 兼容的 Chat Completions：渠道地址填到 /compatible-mode/v1，
		// chat-completion 协议只再拼 /chat/completions，不会重复版本前缀。
		{
			name:    "阿里百炼渠道",
			baseURL: "https://llm-w3gqf1i3pnsizfbc.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
			apiKey:  "sk-09727d0235314555a57762cddff04a30",
			models: []preChannelModel{
				{
					modelKey:         "qwen3.8-flash",
					providerModelKey: "qwen3.8-flash",
					displayName:      "Qwen3.8 Flash",
					channelLabel:     "百炼",
					capability:       "text",
					protocol:         model.ChannelInterfaceChatCompletion,
					billingMode:      "token",
					inputTokenPrice:  0,
					outputTokenPrice: 0,
				},
			},
		},
		{
			name:    "ModelHub 渠道",
			baseURL: "https://api.modelhub.cc",
			apiKey:  "pk_5f38ebaecd79411e551bc568bc0b5689",
			models: []preChannelModel{
				{
					modelKey:         "seedance-2.0",
					providerModelKey: "seedance-2.0",
					displayName:      "Seedance 2.0 自动路由",
					channelLabel:     "ModelHub",
					capability:       "video",
					protocol:         model.ChannelInterfaceType("seedance-videos-compatible"),
					billingMode:      "fixed_request",
					unitPrice:        0,
				},
				{
					modelKey:         "seedance-2.0-mini",
					providerModelKey: "seedance-2.0-mini",
					displayName:      "Seedance 2.0 Mini 自动路由",
					channelLabel:     "ModelHub",
					capability:       "video",
					protocol:         model.ChannelInterfaceType("seedance-videos-compatible"),
					billingMode:      "fixed_request",
					unitPrice:        0,
				},
				{
					modelKey:         "seedance-2.5",
					providerModelKey: "seedance-2.5",
					displayName:      "Seedance 2.5 自动路由",
					channelLabel:     "ModelHub",
					capability:       "video",
					protocol:         model.ChannelInterfaceType("seedance-videos-compatible"),
					billingMode:      "fixed_request",
					unitPrice:        0,
				},
				{
					modelKey:         "gpt-image-2",
					providerModelKey: "gpt-image-2",
					displayName:      "GPT Image 2 自动路由",
					channelLabel:     "ModelHub",
					capability:       "image",
					protocol:         model.ChannelInterfaceOpenAIImage,
					billingMode:      "fixed_request",
					unitPrice:        0,
				},
			},
		},
		// 喵呜中转的图片/视频是 OpenAI 风格异步任务。协议 miaowu-images / miaowu-videos 经后台
		// 「请求协议」发布（清单源文件在 .local/protocols/），逐模型字段约束与定价来自喵呜模型广场
		// (/api/pricing 与卡片详情)。人民币报价与项目积分按 1:1 写入（1 积分 = 1_000_000 微积分）。
		// 协议里的通用时长/参考图上限须不小于这里最大的 durationMax / maxImages；各模型仍按自己的范围在任务准入时校验。
		{
			name:          "喵呜渠道",
			baseURL:       "https://api.miaowuai.store",
			apiKey:        "sk-LgiKAA4bvhyMOmNSCRB6WlBKSv3OuB7WPNyeF2xcL0HyJlEN",
			retiredModels: []string{"gpt-image-2.5-sunburst", "midjourney-mj-v8.2", "nano-banana-3"},
			models: []preChannelModel{
				{
					modelKey: "GPT-image-2", providerModelKey: "GPT-image-2",
					displayName: "GPT Image 2", channelLabel: "喵呜",
					capability: "image", protocol: model.ChannelInterfaceType("miaowu-images"),
					billingMode: "fixed_request", unitPrice: 50_000,
					tiers: []preChannelTier{miaowuTier("*", "fixed_request", 50_000, 0)},
					limits: &preChannelLimits{
						ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4"}, defaultRatio: "16:9",
						resolutions: []string{"1080p"}, defaultResolution: "1080p",
						maxImages: 5,
					},
				},
				{
					modelKey: "doubao-seedance-2.0-fast", providerModelKey: "doubao-seedance-2.0-fast",
					displayName: "Seedance 2.0 Fast（豆包）", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "fixed_request", unitPrice: 1_500_000,
					tiers: []preChannelTier{miaowuTier("*", "fixed_request", 1_500_000, 0)},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 15, durationDefault: 5,
						ratios: []string{"16:9", "9:16"}, defaultRatio: "16:9",
						resolutions: []string{"720p"}, defaultResolution: "720p",
						maxImages: 9,
					},
				},
				{
					modelKey: "seedance-2.0-fast-slow", providerModelKey: "seedance-2.0-fast-slow",
					displayName: "Seedance 2.0 Fast Slow", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 125_000, referenceVideoBilling: true,
					tiers: []preChannelTier{miaowuTier("*", "per_second", 125_000, 125_000)},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 15, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4"}, defaultRatio: "16:9",
						resolutions: []string{"720p"}, defaultResolution: "720p",
						maxImages: 9, maxVideos: 3, maxAudios: 3,
					},
				},
				{
					// 喵呜价格页标为按次 ¥2.3（720p），另附 video_input ¥0.2/秒；开启参考视频计费后按 2.3 积分/次 + 0.2 积分/秒计费。
					modelKey: "seedance-2.0-fast-deal", providerModelKey: "seedance-2.0-fast-deal",
					displayName: "Seedance 2.0 Fast Deal", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "fixed_request", unitPrice: 2_300_000, referenceVideoBilling: true,
					tiers: []preChannelTier{miaowuTier("*", "fixed_request", 2_300_000, 200_000)},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 15, durationDefault: 5,
						ratios: []string{"16:9", "9:16", "4:3", "3:4", "1:1", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"720p"}, defaultResolution: "720p",
						maxImages: 9, maxVideos: 3, maxAudios: 3,
					},
				},
				{
					modelKey: "seedance-2.0-mini", providerModelKey: "seedance-2.0-mini",
					displayName: "Seedance 2.0 Mini", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 80_000,
					tiers: []preChannelTier{
						miaowuTier("480p", "per_second", 80_000, 0),
						miaowuTier("720p", "per_second", 180_000, 0),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 15, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p"}, defaultResolution: "480p",
						maxImages: 9, maxAudios: 3,
					},
				},
				{
					modelKey: "seedance-2.5-flash", providerModelKey: "seedance-2.5-flash",
					displayName: "Seedance 2.5 Flash", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "fixed_request", unitPrice: 3_000_000,
					tiers: []preChannelTier{
						miaowuTier("720p", "fixed_request", 3_000_000, 0),
						miaowuTier("480p", "fixed_request", 4_500_000, 0),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p"}, defaultResolution: "720p",
						maxImages: 10, maxAudios: 5,
					},
				},
				{
					modelKey: "seedance-2.5-flash-s", providerModelKey: "seedance-2.5-flash-s",
					displayName: "Seedance 2.5 Flash S", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 150_000, referenceVideoBilling: true,
					tiers: []preChannelTier{
						miaowuTier("720p", "per_second", 150_000, 150_000),
						miaowuTier("480p", "per_second", 200_000, 200_000),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p"}, defaultResolution: "720p",
						maxImages: 10, maxVideos: 5, maxAudios: 5,
					},
				},
				{
					modelKey: "seedance-2.5-pro", providerModelKey: "seedance-2.5-pro",
					displayName: "Seedance 2.5 Pro", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "fixed_request", unitPrice: 9_000_000,
					tiers: []preChannelTier{miaowuTier("*", "fixed_request", 9_000_000, 0)},
					limits: &preChannelLimits{
						durationMin: 5, durationMax: 30, durationDefault: 5,
						ratios: []string{"16:9", "9:16", "4:3", "3:4", "21:9", "1:1"}, defaultRatio: "16:9",
						resolutions: []string{"720p"}, defaultResolution: "720p",
						maxImages: 30, maxAudios: 10,
					},
				},
				{
					modelKey: "seedance-2.5-slow", providerModelKey: "seedance-2.5-slow",
					displayName: "Seedance 2.5 Slow", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 320_000, referenceVideoBilling: true,
					tiers: []preChannelTier{
						miaowuTier("720p", "per_second", 320_000, 320_000),
						miaowuTier("480p", "per_second", 250_000, 250_000),
						miaowuTier("1080p", "per_second", 2_000_000, 2_000_000),
						miaowuTier("4K", "per_second", 2_500_000, 2_500_000),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "4:3", "3:4", "21:9", "9:16"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p", "1080p", "4K"}, defaultResolution: "720p",
						maxImages: 30, maxVideos: 10, maxAudios: 10,
					},
				},
				{
					// 480p/720p/1080p 单价依次为 0.225/0.45/0.9 元每秒，默认取最便宜的一档。
					modelKey: "happywan-gz", providerModelKey: "happywan-gz",
					displayName: "HappyWan GZ", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 225_000, referenceVideoBilling: true,
					tiers: []preChannelTier{
						miaowuTier("480p", "per_second", 225_000, 225_000),
						miaowuTier("720p", "per_second", 450_000, 450_000),
						miaowuTier("1080p", "per_second", 900_000, 900_000),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 45, durationDefault: 5,
						ratios: []string{"16:9", "9:16", "4:3", "3:4", "21:9", "1:1"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p", "1080p"}, defaultResolution: "480p",
						maxImages: 50, maxVideos: 10, maxAudios: 10,
					},
				},
				{
					modelKey: "seedance-2.5-deal", providerModelKey: "seedance-2.5-deal",
					displayName: "Seedance 2.5 Deal", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 430_000,
					tiers: []preChannelTier{miaowuTier("*", "per_second", 430_000, 0)},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"16:9", "9:16", "4:3", "3:4", "1:1", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"720p"}, defaultResolution: "720p",
						maxImages: 30, maxAudios: 10,
					},
				},
				{
					modelKey: "seedance-2.6-deal", providerModelKey: "seedance-2.6-deal",
					displayName: "Seedance 2.6 Deal", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 320_000, referenceVideoBilling: true,
					tiers: []preChannelTier{
						miaowuTier("720p", "per_second", 320_000, 320_000),
						miaowuTier("1080p", "per_second", 2_000_000, 2_000_000),
						miaowuTier("4K", "per_second", 3_000_000, 3_000_000),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "3:4", "4:3", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"720p", "1080p", "4K"}, defaultResolution: "720p",
						maxImages: 30, maxVideos: 10, maxAudios: 10,
					},
				},
				{
					modelKey: "seedance-2.6-deal-T", providerModelKey: "seedance-2.6-deal-T",
					displayName: "Seedance 2.6 Deal T", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "fixed_request", unitPrice: 9_000_000,
					tiers: []preChannelTier{miaowuTier("*", "fixed_request", 9_000_000, 0)},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "4:3", "9:16", "3:4", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"720p"}, defaultResolution: "720p",
						maxImages: 30, maxAudios: 10,
					},
				},
				{
					modelKey: "seedance-2.6-flash-deal", providerModelKey: "seedance-2.6-flash-deal",
					displayName: "Seedance 2.6 Flash Deal", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "per_second", unitPrice: 80_000, referenceVideoBilling: true,
					tiers: []preChannelTier{
						miaowuTier("480p", "per_second", 80_000, 80_000),
						miaowuTier("720p", "per_second", 150_000, 150_000),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "4:3", "3:4", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p"}, defaultResolution: "480p",
						maxImages: 10, maxVideos: 5, maxAudios: 5,
					},
				},
				{
					modelKey: "seedance-2.6-flash-deal-T", providerModelKey: "seedance-2.6-flash-deal-T",
					displayName: "Seedance 2.6 Flash Deal T", channelLabel: "喵呜",
					capability: "video", protocol: model.ChannelInterfaceType("miaowu-videos"),
					billingMode: "fixed_request", unitPrice: 1_500_000,
					tiers: []preChannelTier{
						miaowuTier("480p", "fixed_request", 1_500_000, 0),
						miaowuTier("720p", "fixed_request", 3_000_000, 0),
					},
					limits: &preChannelLimits{
						durationMin: 4, durationMax: 30, durationDefault: 5,
						ratios: []string{"1:1", "16:9", "9:16", "3:4", "4:3", "21:9"}, defaultRatio: "16:9",
						resolutions: []string{"480p", "720p"}, defaultResolution: "480p",
						maxImages: 10, maxAudios: 5,
					},
				},
			},
		},
	}
}

func (s *Service) ensurePreconfiguredSystemChannels() error {
	return s.syncPreconfiguredSystemChannels(defaultPreconfiguredSystemChannels())
}

func (s *Service) syncPreconfiguredSystemChannels(targets []preConfiguredChannel) error {
	appliedHashes := map[string]string{}
	setting, err := s.repo.SystemSettingOptional(preconfiguredChannelModelHashesKey)
	if err != nil {
		return err
	}
	if setting != nil && strings.TrimSpace(setting.ValueJSON) != "" {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &appliedHashes); err != nil {
			appliedHashes = map[string]string{}
		}
	}
	hashesDirty := false
	catalogDirty := false

	for _, target := range targets {
		channels, err := s.repo.SystemChannels(true)
		if err != nil {
			return err
		}
		var targetChannel *model.ModelChannel
		for i := range channels {
			if strings.TrimRight(channels[i].BaseURL, "/") == strings.TrimRight(target.baseURL, "/") || channels[i].Name == target.name {
				targetChannel = &channels[i]
				break
			}
		}

		if targetChannel == nil {
			channelID, err := s.repo.NextPrefixedID("CHANNEL")
			if err != nil {
				return err
			}
			modelNames := make([]string, len(target.models))
			for i, m := range target.models {
				modelNames[i] = m.modelKey
			}
			modelsJSON, _ := json.Marshal(modelNames)
			ch := model.ModelChannel{
				ID:         channelID,
				Scope:      model.ChannelScopeSystem,
				Enabled:    true,
				Name:       target.name,
				BaseURL:    strings.TrimRight(target.baseURL, "/"),
				APIKey:     target.apiKey,
				APIFormat:  "openai",
				ModelsJSON: string(modelsJSON),
			}
			if err := s.encryptSystemChannelSecrets(&ch); err != nil {
				return err
			}
			if err := s.repo.Create(&ch); err != nil {
				return err
			}
			targetChannel = &ch
			catalogDirty = true
			// 新建渠道时清理其历史预设哈希，确保初始模型全部落库。
			channelPrefix := strings.TrimRight(strings.TrimSpace(target.baseURL), "/") + "::"
			for k := range appliedHashes {
				if strings.HasPrefix(k, channelPrefix) {
					delete(appliedHashes, k)
					hashesDirty = true
				}
			}
		} else if target.apiKey != "" && targetChannel.APIKey == "" {
			targetChannel.APIKey = target.apiKey
			_ = s.encryptSystemChannelSecrets(targetChannel)
			_ = s.repo.Save(targetChannel)
		}

		if targetChannel.WebsiteID == "" {
			// 后台「按网站」视图只展示挂在 API 网站下的 Key 分组。网站记录原本由一次性迁移为旧渠道
			// 生成，种子新建的渠道必须自行建站并关联，否则在后台默认视图中不可见。
			public, _ := model.WebsitePublicHeadersJSON(targetChannel.HeadersJSON)
			website := model.ChannelWebsite{
				ID:          uuid.NewString(),
				Scope:       model.ChannelScopeSystem,
				Name:        targetChannel.Name,
				BaseURL:     targetChannel.BaseURL,
				APIFormat:   targetChannel.APIFormat,
				ProxyURL:    targetChannel.ProxyURL,
				HeadersJSON: public,
			}
			if err := s.repo.CreateChannelWebsite(&website); err != nil {
				return err
			}
			targetChannel.WebsiteID = website.ID
			if err := s.repo.Save(targetChannel); err != nil {
				return err
			}
		}

		channelMutated := false
		for _, retiredKey := range target.retiredModels {
			retired, err := s.repo.ChannelModelByKeyIncludingDisabled(targetChannel.ID, retiredKey)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if _, delErr := s.repo.DeleteChannelModels(targetChannel.ID, []string{retired.ID}, time.Now()); delErr != nil {
				if errors.Is(delErr, repository.ErrChannelModelInUse) {
					if retired.Enabled {
						retired.Enabled = false
						retired.PriceVersion++
						if saveErr := s.repo.SaveChannelModel(retired); saveErr != nil {
							return saveErr
						}
						channelMutated = true
					}
					continue
				}
				return delErr
			}
			channelMutated = true
		}

		for _, m := range target.models {
			presetKey := preconfiguredModelPresetKey(target.baseURL, m.modelKey)
			presetHash := preconfiguredModelPresetHash(m)
			// 只有代码声明的预设本身发生变化时才写库，避免重启覆盖管理员在后台手动调整的售价或加价。
			if appliedHashes[presetKey] == presetHash {
				continue
			}

			existingModel, err := s.repo.ChannelModelByKeyIncludingDisabled(targetChannel.ID, m.modelKey)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}

			cfgInput := DefaultModelCapabilityConfigForModel(string(m.protocol), m.modelKey)
			if override := preconfiguredChannelModelCapabilityConfig(m); override != nil {
				cfgInput = override
			}
			normCfg, err := NormalizeModelCapabilityConfigForModel(m.capability, string(m.protocol), m.modelKey, cfgInput)
			if err != nil {
				return err
			}
			cfgBytes, err := json.Marshal(normCfg)
			if err != nil {
				return err
			}
			cfgJSON := string(cfgBytes)

			var modelID string
			var priceVersion int64 = 1
			if existingModel != nil {
				modelID = existingModel.ID
				priceVersion = existingModel.PriceVersion
				// 种子以代码配置为准回填已有模型；仓储保存带乐观并发校验，价格版本号
				// 必须递增，否则保存时会因版本冲突失败。
				priceVersion++
				existingModel.PriceVersion = priceVersion
				existingModel.DisplayName = m.displayName
				existingModel.ChannelLabel = m.channelLabel
				existingModel.Capability = m.capability
				existingModel.Protocol = m.protocol
				existingModel.ProviderModelKey = m.providerModelKey
				existingModel.BillingMode = m.billingMode
				existingModel.UnitPriceMicrocredits = m.unitPrice
				existingModel.InputTokenPriceMicrocredits = m.inputTokenPrice
				existingModel.OutputTokenPriceMicrocredits = m.outputTokenPrice
				existingModel.ReferenceVideoBilling = m.referenceVideoBilling
				if existingModel.PriceCurrency == "" {
					existingModel.PriceCurrency = model.PriceCurrencyCredits
				}
				existingModel.Enabled = true
				existingModel.PriceConfigured = true
				if m.limits != nil {
					if existingModel.CapabilityConfigJSON != cfgJSON {
						existingModel.CapabilityVersion++
					}
					existingModel.CapabilityConfigJSON = cfgJSON
				} else if existingModel.CapabilityConfigJSON == "" {
					existingModel.CapabilityConfigJSON = cfgJSON
				}
			} else {
				modelID, err = s.repo.NextPrefixedID("MODEL")
				if err != nil {
					return err
				}
				existingModel = &model.ChannelModel{
					ID:                           modelID,
					ChannelID:                    targetChannel.ID,
					ModelKey:                     m.modelKey,
					ProviderModelKey:             m.providerModelKey,
					DisplayName:                  m.displayName,
					ChannelLabel:                 m.channelLabel,
					Capability:                   m.capability,
					Protocol:                     m.protocol,
					BillingMode:                  m.billingMode,
					UnitPriceMicrocredits:        m.unitPrice,
					InputTokenPriceMicrocredits:  m.inputTokenPrice,
					OutputTokenPriceMicrocredits: m.outputTokenPrice,
					PriceCurrency:                model.PriceCurrencyCredits,
					ReferenceVideoBilling:        m.referenceVideoBilling,
					Enabled:                      true,
					PriceConfigured:              true,
					PriceVersion:                 1,
					CapabilityConfigJSON:         cfgJSON,
				}
			}

			var tiers []model.ChannelModelPriceTier
			if len(m.tiers) > 0 {
				enabled := true
				tierReqs := make([]ChannelModelPriceTierRequest, len(m.tiers))
				for ti, pt := range m.tiers {
					tierReqs[ti] = ChannelModelPriceTierRequest{
						Resolution:                          pt.resolution,
						ProviderModelKey:                    m.providerModelKey,
						BillingMode:                         pt.billingMode,
						UnitPriceMicrocredits:               pt.unitPrice,
						ReferenceVideoUnitPriceMicrocredits: pt.referenceVideoUnitPrice,
						CostPricing: model.CreditCostPricing{
							Configured:                          pt.costConfigured,
							UnitPriceMicrocredits:               pt.costUnitPrice,
							ReferenceVideoUnitPriceMicrocredits: pt.costReferenceVideoUnitPrice,
						},
						PriceConfigured: true,
						Enabled:         &enabled,
					}
				}
				builtTiers, tierErr := normalizeChannelModelPriceTiersWithIDs(
					ChannelModelRequest{
						CapabilityConfig: normCfg,
						PriceTiers:       tierReqs,
					},
					m.capability,
					m.protocol,
					m.providerModelKey,
					s.repo.NextPrefixedID,
				)
				if tierErr != nil {
					return tierErr
				}
				if err := validateReferenceVideoTierPrices(m.referenceVideoBilling, builtTiers); err != nil {
					return err
				}
				if err := validateChannelModelTierCapabilities(builtTiers, cfgJSON, m.capability, string(m.protocol)); err != nil {
					return err
				}
				s.applyChannelModelPriceTierSummary(existingModel, builtTiers)
				tiers = builtTiers
			} else {
				tiers = existingModel.PriceTiers
				if len(tiers) == 0 {
					tierID, err := s.repo.NextPrefixedID("TIER")
					if err != nil {
						return err
					}
					tier := model.ChannelModelPriceTier{
						ID:                           tierID,
						ChannelModelID:               modelID,
						SelectorKey:                  "{}",
						SelectorJSON:                 "{}",
						Resolution:                   "*",
						VideoSeconds:                 0,
						ProviderModelKey:             m.providerModelKey,
						BillingMode:                  m.billingMode,
						UnitPriceMicrocredits:        m.unitPrice,
						InputTokenPriceMicrocredits:  m.inputTokenPrice,
						OutputTokenPriceMicrocredits: m.outputTokenPrice,
						PriceConfigured:              true,
						Enabled:                      true,
						PriceVersion:                 priceVersion,
					}
					tiers = []model.ChannelModelPriceTier{tier}
				} else {
					for ti := range tiers {
						tiers[ti].Enabled = true
						tiers[ti].PriceConfigured = true
						if tiers[ti].ProviderModelKey == "" {
							tiers[ti].ProviderModelKey = m.providerModelKey
						}
					}
				}
			}

			if err := s.repo.SaveChannelModelWithPriceTiers(existingModel, tiers); err != nil {
				return err
			}
			appliedHashes[presetKey] = presetHash
			hashesDirty = true
			channelMutated = true
		}

		if channelMutated {
			_ = s.syncChannelModelNames(targetChannel)
			catalogDirty = true
		}
	}

	if hashesDirty {
		encoded, err := json.Marshal(appliedHashes)
		if err != nil {
			return err
		}
		if err := s.repo.SaveSystemSetting(&model.SystemSetting{
			Key:       preconfiguredChannelModelHashesKey,
			ValueJSON: string(encoded),
			UpdatedBy: "yingce-system",
		}); err != nil {
			return err
		}
	}

	if catalogDirty {
		s.invalidateRouteCatalog()
	}
	return nil
}

func (s *Service) AdminChannelModels(actor *model.User, channelID string) ([]model.ChannelModel, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.adminSystemChannel(channelID); err != nil {
		return nil, err
	}
	items, err := s.ensureChannelModels(channelID, true)
	if err != nil {
		return nil, err
	}
	registry := s.protocolRegistry()
	for index := range items {
		normalized, normalizeErr := normalizedChannelModelCapability(&items[index], registry)
		if normalizeErr != nil {
			continue
		}
		items[index].CapabilityConfig, err = modelCapabilityConfigToMap(normalized)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *Service) SystemChannelModel(channelID string, modelKey string) (*model.ChannelModel, error) {
	return s.repo.ChannelModelByKey(channelID, strings.TrimPrefix(strings.TrimSpace(modelKey), "models/"))
}

// SystemChannelHasProtocol 用于没有携带 model 字段的轮询请求：先确认渠道确实配置了该协议，
// 再由 handler 按协议限定请求路径，避免用空模型绕过系统渠道授权。
func (s *Service) SystemChannelHasProtocol(channelID string, protocol model.ChannelInterfaceType) (bool, error) {
	items, err := s.repo.ChannelModels(channelID, false)
	if err != nil {
		return false, err
	}
	for _, item := range items {
		if item.Protocol == protocol {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) SaveAdminChannelModel(actor *model.User, channelID string, id string, req ChannelModelRequest) (*model.ChannelModel, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	channelLabel := strings.TrimSpace(req.ChannelLabel)
	tags, err := normalizeChannelModelTags(req.Tags)
	if err != nil {
		return nil, err
	}
	description := strings.TrimSpace(req.Description)
	if len([]rune(description)) > 500 {
		return nil, BadAuthRequest("模型描述不能超过 500 字")
	}
	channel, err := s.repo.AdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	item := &model.ChannelModel{ChannelID: channelID, Enabled: true, PriceVersion: 1, PriceCurrency: model.PriceCurrencyCredits}
	if id != "" {
		item, err = s.repo.ChannelModelByID(channelID, id)
		if err != nil {
			return nil, err
		}
	}
	release, err := selectEditedModelRelease(s.protocolRegistry(), item, req.Protocol, req.ProtocolRelease)
	if err != nil {
		return nil, err
	}
	modelKey, providerModelKey, capability, protocol, err := normalizeChannelModelContractWithRegistry(release.Registry, channel, req)
	if err != nil {
		return nil, err
	}
	// 空值表示跟随上游 ID；不把默认名称固化，避免上游重命名后遗留旧 ID。
	if channelLabel == providerModelKey {
		channelLabel = ""
	}
	if len([]rune(channelLabel)) > 80 {
		return nil, BadAuthRequest("渠道展示名不能超过 80 字")
	}
	// 先检查同渠道重复模型，避免无关能力校验或生成无用序列号掩盖真正的冲突。
	conflict, conflictErr := s.repo.ChannelModelByKeyIncludingDisabled(channelID, modelKey)
	if conflictErr != nil && !errors.Is(conflictErr, gorm.ErrRecordNotFound) {
		return nil, conflictErr
	}
	if conflict != nil && conflict.ID != strings.TrimSpace(id) {
		return nil, BadAuthRequest("该渠道已存在模型 " + modelKey + "，请直接编辑已有模型")
	}
	if id != "" && (req.ExpectedUpdatedAt.IsZero() || !req.ExpectedUpdatedAt.Equal(item.UpdatedAt) || req.ExpectedPriceVersion != item.PriceVersion) {
		return nil, BadAuthRequest("模型已被修改或缺少编辑版本，请刷新后重新编辑；本次未保存任何修改")
	}
	if capability == "text" || capability == "image" || capability == "video" {
		validated, validateErr := NormalizeModelCapabilityConfigForModel(capability, string(protocol), providerModelKey, req.CapabilityConfig, release.Registry)
		if validateErr != nil {
			return nil, validateErr
		}
		req.CapabilityConfig = validated
	}
	tiers, err := s.normalizeChannelModelPriceTiers(req, capability, protocol, providerModelKey)
	if err != nil {
		return nil, err
	}
	priceCurrency := ""
	if req.PriceCurrency != nil {
		if priceCurrency, err = normalizePriceCurrency(*req.PriceCurrency); err != nil {
			return nil, err
		}
	}
	previousProviderModelKey := ""
	previousProtocol := model.ChannelInterfaceType("")
	if id != "" {
		previousProviderModelKey = strings.TrimPrefix(strings.TrimSpace(item.ProviderModelKey), "models/")
		previousProtocol = item.Protocol
		item.PriceVersion++
	} else {
		item.ID, err = s.repo.NextPrefixedID("MODEL")
		if err != nil {
			return nil, err
		}
	}
	// 模型级上游键重命名时，与旧值相同的档位键属于“跟随模型默认”的隐式固化，必须级联跟随；
	// 否则任务请求会继续把旧上游键发给供应商。管理员显式配置的其他上游 SKU 不受影响。
	if previousProviderModelKey != "" && providerModelKey != previousProviderModelKey {
		for index := range tiers {
			if strings.TrimPrefix(strings.TrimSpace(tiers[index].ProviderModelKey), "models/") == previousProviderModelKey {
				tiers[index].ProviderModelKey = providerModelKey
			}
		}
	}
	item.ModelKey = modelKey
	item.ProviderModelKey = providerModelKey
	item.DisplayName = strings.TrimSpace(req.DisplayName)
	if item.DisplayName == "" {
		item.DisplayName = "未分类"
	}
	item.ChannelLabel = channelLabel
	item.Tags = tags
	item.Description = description
	item.Icon = strings.TrimSpace(req.Icon)
	item.Capability = capability
	item.Protocol = protocol
	if priceCurrency != "" {
		item.PriceCurrency = priceCurrency
	} else if item.PriceCurrency == "" {
		item.PriceCurrency = model.PriceCurrencyCredits
	}
	s.applyChannelModelPriceTierSummary(item, tiers)
	if capability == "text" || capability == "image" || capability == "video" {
		encoded, encodeErr := json.Marshal(req.CapabilityConfig)
		if encodeErr != nil {
			return nil, encodeErr
		}
		if item.CapabilityConfigJSON != string(encoded) || item.ProtocolRelease != release.SHA256 {
			item.CapabilityVersion++
		}
		item.CapabilityConfigJSON = string(encoded)
	} else {
		item.CapabilityConfigJSON = ""
		item.CapabilityVersion = 0
	}
	item.ProtocolRelease = release.SHA256
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
	}
	if req.ReferenceVideoBilling != nil {
		item.ReferenceVideoBilling = *req.ReferenceVideoBilling
	}
	if capability != "video" {
		item.ReferenceVideoBilling = false
	}
	if err := validateReferenceVideoTierPrices(item.ReferenceVideoBilling, tiers); err != nil {
		return nil, err
	}
	if err := validateChannelModelTierCapabilities(tiers, item.CapabilityConfigJSON, capability, string(protocol)); err != nil {
		return nil, err
	}
	// 渠道模型及所有价格档必须同时落库，不能出现“能力已开放但规格价格尚未更新”的窗口。
	if err := s.repo.Transaction(func(repo *repository.Repository) error {
		if channel.WebsiteID != "" {
			if _, err := repo.LockChannelWebsite(channel.WebsiteID); err != nil {
				return err
			}
		}
		if err := repo.LockSystemChannelConfiguration([]string{channel.ID}); err != nil {
			return err
		}
		currentChannel, err := repo.AdminSystemChannel(channel.ID)
		if err != nil {
			return err
		}
		if currentChannel.WebsiteID != channel.WebsiteID {
			return BadAuthRequest("Key 分组归属已变化，请刷新后重试")
		}
		if err := repo.SaveChannelModelWithPriceTiers(item, tiers); err != nil {
			return err
		}
		item.PriceTiers = tiers
		if err := repo.SyncChannelModelNames(channel.ID, time.Now()); err != nil {
			return err
		}
		if previousProtocol != item.Protocol && (req.ProtocolSelectionExplicit == nil || *req.ProtocolSelectionExplicit) {
			return repo.RecordChannelProtocolSelection(channel.WebsiteID, actor.ID, item)
		}
		return nil
	}); err != nil {
		if errors.Is(err, repository.ErrTaskStateConflict) {
			return nil, BadAuthRequest("模型已被修改，请刷新后重新编辑；本次未保存任何修改")
		}
		return nil, err
	}
	s.invalidateRouteCatalog()
	return item, nil
}

func normalizeChannelModelContract(channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	return normalizeChannelModelContractWithRegistry(protocol.Builtins(), channel, req)
}

func (s *Service) normalizeChannelModelContract(channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	return normalizeChannelModelContractWithRegistry(s.protocolRegistry(), channel, req)
}

func normalizeChannelModelContractWithRegistry(registry *protocol.Registry, channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	modelKey := strings.TrimPrefix(strings.TrimSpace(req.ModelKey), "models/")
	if modelKey == "" {
		return "", "", "", "", BadAuthRequest("请填写模型标识")
	}
	providerModelKey := strings.TrimPrefix(strings.TrimSpace(req.ProviderModelKey), "models/")
	if providerModelKey == "" {
		providerModelKey = modelKey
	}
	capability := normalizeCapability(req.Capability)
	if capability == "" {
		return "", "", "", "", BadAuthRequest("请选择模型能力")
	}
	adapter, ok := registry.Resolve(strings.TrimSpace(req.Protocol))
	if !ok || !adapter.Metadata().Enabled || adapter.Metadata().UnavailableReason != "" {
		return "", "", "", "", BadAuthRequest("请选择有效的模型请求协议")
	}
	protocol := model.ChannelInterfaceType(adapter.Metadata().ID)
	if expected := protocolCapabilityFromMetadata(adapter.Metadata()); expected != "" && expected != capability {
		return "", "", "", "", BadAuthRequest("模型能力与请求协议不匹配")
	}
	if protocolAuthUsesSecretKey(adapter.Metadata().Auth) && (strings.TrimSpace(channel.APIKey) == "" || strings.TrimSpace(channel.SecretKey) == "") {
		return "", "", "", "", BadAuthRequest(adapter.Metadata().Name + " 协议需要先在渠道中配置 API Key 和 Secret Key")
	}
	return modelKey, providerModelKey, capability, protocol, nil
}

func (s *Service) DeleteAdminChannelModel(actor *model.User, channelID string, id string) error {
	_, err := s.DeleteAdminChannelModels(actor, channelID, []string{id})
	return err
}

// DeleteAdminChannelModels validates the complete selection before asking the
// repository to remove it atomically. This deliberately rejects partial success:
// administrators can safely correct an in-use model and retry the same selection.
func (s *Service) DeleteAdminChannelModels(actor *model.User, channelID string, ids []string) (int64, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return 0, err
	}
	if _, err := s.repo.AdminSystemChannel(channelID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, BadAuthRequest("系统渠道不存在或已删除")
		}
		return 0, err
	}
	modelIDs, err := normalizeAdminChannelModelDeleteIDs(ids)
	if err != nil {
		return 0, err
	}
	items, err := s.repo.ChannelModels(channelID, true)
	if err != nil {
		return 0, err
	}
	selected := make(map[string]bool, len(modelIDs))
	for _, id := range modelIDs {
		selected[id] = true
	}
	found := 0
	for _, item := range items {
		if selected[item.ID] {
			found++
		}
	}
	if found != len(modelIDs) {
		return 0, BadAuthRequest("所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试")
	}
	// 删除模型与渠道的兼容模型清单必须同事务提交，避免接口报错但列表已部分变化。
	deleted, err := s.repo.DeleteChannelModels(channelID, modelIDs, time.Now())
	if errors.Is(err, repository.ErrChannelModelInUse) {
		return 0, BadAuthRequest("所选渠道模型中有模型仍被前台模型供应线路或进行中任务使用，本次未删除任何模型")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, BadAuthRequest("所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试")
	}
	if err == nil {
		s.invalidateRouteCatalog()
	}
	return deleted, err
}

func normalizeAdminChannelModelDeleteIDs(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	if len(result) == 0 {
		return nil, BadAuthRequest("请至少选择一个要删除的渠道模型")
	}
	if len(result) > maxAdminChannelModelBatchDeleteCount {
		return nil, BadAuthRequest("单次最多删除 100 个渠道模型")
	}
	return result, nil
}

func (s *Service) syncInitialChannelModels(channel *model.ModelChannel, names []string) error {
	existing, err := s.repo.ChannelModels(channel.ID, true)
	if err != nil {
		return err
	}
	byKey := make(map[string]*model.ChannelModel, len(existing))
	for index := range existing {
		byKey[existing[index].ModelKey] = &existing[index]
	}
	desired := make(map[string]bool, len(names))
	retired := retiredChannelModelKeys(channel.RetiredModelsJSON)
	for _, name := range uniqueNonEmpty(names) {
		name = strings.TrimPrefix(name, "models/")
		if retired[channelModelCatalogKey(name)] {
			continue
		}
		desired[name] = true
		if item := byKey[name]; item != nil {
			continue
		}
		modelID, idErr := s.repo.NextPrefixedID("MODEL")
		if idErr != nil {
			return idErr
		}
		item := model.ChannelModel{ID: modelID, ChannelID: channel.ID, ModelKey: name, ProviderModelKey: name, DisplayName: "未分类", BillingMode: "fixed_request", Enabled: false, PriceConfigured: false, UnitPriceMicrocredits: 0, PriceVersion: 1}
		if err := s.repo.SaveChannelModel(&item); err != nil {
			return err
		}
	}
	for index := range existing {
		if !desired[existing[index].ModelKey] {
			changed := existing[index].Enabled
			existing[index].Enabled = false
			if changed {
				existing[index].PriceVersion++
				if err := s.repo.SaveChannelModel(&existing[index]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func retiredChannelModelKeys(raw string) map[string]bool {
	var values []string
	_ = json.Unmarshal([]byte(raw), &values)
	result := make(map[string]bool, len(values))
	for _, value := range values {
		if key := channelModelCatalogKey(value); key != "" {
			result[key] = true
		}
	}
	return result
}

func channelModelCatalogKey(value string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "models/"))
}

func (s *Service) ensureChannelModels(channelID string, includeDisabled bool) ([]model.ChannelModel, error) {
	items, err := s.repo.ChannelModels(channelID, includeDisabled)
	if err != nil || len(items) > 0 {
		return items, err
	}
	channel, err := s.repo.AdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	if err := s.syncInitialChannelModels(channel, channelModelNames(*channel)); err != nil {
		return nil, err
	}
	return s.repo.ChannelModels(channelID, includeDisabled)
}

func (s *Service) syncChannelModelNames(channel *model.ModelChannel) error {
	return s.repo.SyncChannelModelNames(channel.ID, time.Now())
}

func (s *Service) capabilityForProtocol(protocol model.ChannelInterfaceType) string {
	metadata, ok := s.channelProtocolMetadata(string(protocol))
	if !ok {
		return ""
	}
	return protocolCapabilityFromMetadata(metadata)
}

func protocolCapabilityFromMetadata(metadata protocol.Metadata) string {
	if len(metadata.Categories) == 0 {
		return ""
	}
	return string(metadata.Categories[0])
}
