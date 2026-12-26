package app

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func newFixedRequestReferenceFixture(t *testing.T, enabled bool) (*Service, model.ModelChannel, model.ChannelModel) {
	t.Helper()
	svc, db, channel, channelModel, _ := newVideoTokenQuoteFixture(t)
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", channelModel.ID).Updates(map[string]any{
		"billing_mode":                                 "fixed_request",
		"unit_price_microcredits":                      2_300_000,
		"output_token_price_microcredits":              0,
		"reference_video_unit_price_microcredits":      200_000,
		"cost_configured":                              true,
		"cost_unit_price_microcredits":                 2_300_000,
		"cost_output_token_price_microcredits":         0,
		"cost_reference_video_unit_price_microcredits": 200_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", channelModel.ID).Updates(map[string]any{
		"billing_mode":            "fixed_request",
		"unit_price_microcredits": 2_300_000,
		"reference_video_billing": enabled,
	}).Error; err != nil {
		t.Fatal(err)
	}
	return svc, channel, channelModel
}

func fixedRequestReferenceOrder(t *testing.T, svc *Service, userID string, idempotencyKey string, channel model.ModelChannel, channelModel model.ChannelModel, refCount int, measure func() (int64, error)) (*model.BillingOrder, error) {
	t.Helper()
	intent := ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
	estimate := tokenBillingEstimate{}
	if refCount > 0 {
		intent.Inputs = map[string]int{"video": refCount}
		estimate.ReferenceVideos = referenceVideoUsage{Count: refCount, RecordedMillis: 3_000, RecordedKnown: true, Measure: measure}
	}
	return svc.newBillingOrderWithPriceTier(userID, "task-"+idempotencyKey, idempotencyKey, channel.ID, channelModel.ModelKey, "video", "test", 5, estimate, "", intent)
}

func seedUserCredits(t *testing.T, svc *Service, userID string, available int64) {
	t.Helper()
	account := model.CreditAccount{
		ID:                    model.PersonalCreditAccountID(userID),
		UserID:                userID,
		Kind:                  model.CreditAccountPersonal,
		AvailableMicrocredits: available,
	}
	if err := svc.repo.Create(&account); err != nil {
		t.Fatal(err)
	}
}

func TestFixedRequestReferenceBillingLifecycle(t *testing.T) {
	t.Run("enabled with reference video reserves settles refunds and restores exact amount", func(t *testing.T) {
		svc, channel, channelModel := newFixedRequestReferenceFixture(t, true)
		userID := testGroupUserID(svc)
		seedUserCredits(t, svc, userID, 10_000_000)

		// 1. 报价：2.3 + 5 * 0.2 = 3.3 积分；小数秒按与 per_second 相同的向上取整（4.2s -> 5s）
		quoteIntent := ModelRequestIntent{
			Capability:                "video",
			Inputs:                    map[string]int{"video": 1},
			ReferenceVideoDurationsMs: []int64{4_200},
			Options:                   map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
		}
		quote, err := svc.QuoteChannelModel(userID, ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: quoteIntent})
		if err != nil {
			t.Fatal(err)
		}
		if quote.BillingMode != "fixed_request" || quote.Quantity != 1 || quote.AmountMicrocredits != 3_300_000 || quote.Estimated {
			t.Fatalf("unexpected quote = %#v", quote)
		}
		wantRef := QuoteReferenceVideo{Count: 1, Billed: true, GeneratedSeconds: 0, ReferenceSeconds: 4.2, BilledSeconds: 5}
		if quote.ReferenceVideo == nil || *quote.ReferenceVideo != wantRef {
			t.Fatalf("unexpected quote reference = %#v", quote.ReferenceVideo)
		}

		// 未知时长：复用 per_second 上限 15 秒预估 -> 2.3 + 15 * 0.2 = 5.3 积分
		unknownIntent := quoteIntent
		unknownIntent.ReferenceVideoDurationsMs = nil
		unknownQuote, err := svc.QuoteChannelModel(userID, ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: channelModel.ModelKey, Intent: unknownIntent})
		if err != nil {
			t.Fatal(err)
		}
		if unknownQuote.AmountMicrocredits != 5_300_000 || !unknownQuote.Estimated || unknownQuote.ReferenceVideo == nil || !unknownQuote.ReferenceVideo.Estimated || unknownQuote.ReferenceVideo.BilledSeconds != 15 {
			t.Fatalf("unexpected unknown duration quote = %#v ref=%#v", unknownQuote, unknownQuote.ReferenceVideo)
		}

		// 2. 预扣（reserve）+ 结算（settle）
		order, err := fixedRequestReferenceOrder(t, svc, userID, "settle-order", channel, channelModel, 1, func() (int64, error) { return 4_200, nil })
		if err != nil {
			t.Fatal(err)
		}
		if order.AmountMicrocredits != 3_300_000 || order.ReservedAmountMicrocredits != 3_300_000 || !order.ReferenceVideoBilled || order.ReferenceVideoMillis != 4_200 {
			t.Fatalf("reserved order = %#v", order)
		}
		if err := svc.repo.ReserveBillingOrder(order); err != nil {
			t.Fatal(err)
		}
		acc, err := svc.repo.CreditAccount(userID)
		if err != nil || acc.AvailableMicrocredits != 6_700_000 || acc.ReservedMicrocredits != 3_300_000 {
			t.Fatalf("after reserve account = %#v err=%v", acc, err)
		}
		if err := svc.MarkBillingRunning(order.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.SettleBilling(order.ID, "provider-1"); err != nil {
			t.Fatal(err)
		}
		settledOrder, err := svc.repo.BillingOrder(order.ID)
		if err != nil || settledOrder.Status != model.BillingStatusSettled || settledOrder.ActualAmountMicrocredits != 3_300_000 {
			t.Fatalf("after settle order = %#v err=%v", settledOrder, err)
		}
		acc, _ = svc.repo.CreditAccount(userID)
		if acc.AvailableMicrocredits != 6_700_000 || acc.ReservedMicrocredits != 0 {
			t.Fatalf("after settle account = %#v", acc)
		}
		cost, err := billingCreditCost(*settledOrder)
		if err != nil || cost == nil || *cost != 3_300_000 {
			t.Fatalf("billingCreditCost = %v (err=%v), want 3300000", cost, err)
		}

		// 3. 失败返还 / 退款（refund / release）
		refundOrder, err := fixedRequestReferenceOrder(t, svc, userID, "refund-order", channel, channelModel, 1, func() (int64, error) { return 5_000, nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.repo.ReserveBillingOrder(refundOrder); err != nil {
			t.Fatal(err)
		}
		if err := svc.RefundBilling(refundOrder.ID, "上游生成失败"); err != nil {
			t.Fatal(err)
		}
		afterRefund, _ := svc.repo.BillingOrder(refundOrder.ID)
		if afterRefund.Status != model.BillingStatusRefunded || afterRefund.RefundedAmountMicrocredits != 3_300_000 {
			t.Fatalf("after refund order = %#v", afterRefund)
		}
		acc, _ = svc.repo.CreditAccount(userID)
		if acc.AvailableMicrocredits != 6_700_000 || acc.ReservedMicrocredits != 0 {
			t.Fatalf("after refund account = %#v", acc)
		}

		// 4. 误退款恢复（restore）也按 3.3 积分重扣
		if err := svc.repo.RestoreRefundedBillingOrder(refundOrder.ID, "provider-restored"); err != nil {
			t.Fatal(err)
		}
		acc, _ = svc.repo.CreditAccount(userID)
		if acc.AvailableMicrocredits != 3_400_000 || acc.ReservedMicrocredits != 0 {
			t.Fatalf("after restore account = %#v", acc)
		}
	})

	t.Run("enabled without reference video charges base fixed price 2.3 only", func(t *testing.T) {
		svc, channel, channelModel := newFixedRequestReferenceFixture(t, true)
		userID := testGroupUserID(svc)
		seedUserCredits(t, svc, userID, 5_000_000)

		quote, err := svc.QuoteChannelModel(userID, ChannelModelQuoteRequest{
			ChannelID: channel.ID, ModelKey: channelModel.ModelKey,
			Intent: ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if quote.AmountMicrocredits != 2_300_000 || quote.ReferenceVideo != nil {
			t.Fatalf("quote without ref = %#v ref=%#v", quote, quote.ReferenceVideo)
		}

		order, err := fixedRequestReferenceOrder(t, svc, userID, "no-ref", channel, channelModel, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if order.AmountMicrocredits != 2_300_000 || order.ReferenceVideoBilled {
			t.Fatalf("order without ref = %#v", order)
		}
		if err := svc.repo.ReserveBillingOrder(order); err != nil {
			t.Fatal(err)
		}
		if err := svc.SettleBilling(order.ID, "provider-no-ref"); err != nil {
			t.Fatal(err)
		}
		settled, _ := svc.repo.BillingOrder(order.ID)
		cost, err := billingCreditCost(*settled)
		if err != nil || cost == nil || *cost != 2_300_000 {
			t.Fatalf("cost without ref = %v err=%v", cost, err)
		}
	})

	t.Run("disabled ignores reference videos completely", func(t *testing.T) {
		svc, channel, channelModel := newFixedRequestReferenceFixture(t, false)
		userID := testGroupUserID(svc)

		quote, err := svc.QuoteChannelModel(userID, ChannelModelQuoteRequest{
			ChannelID: channel.ID, ModelKey: channelModel.ModelKey,
			Intent: ModelRequestIntent{
				Capability: "video", Inputs: map[string]int{"video": 1}, ReferenceVideoDurationsMs: []int64{5_000},
				Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if quote.AmountMicrocredits != 2_300_000 || quote.ReferenceVideo != nil {
			t.Fatalf("disabled quote = %#v ref=%#v", quote, quote.ReferenceVideo)
		}

		order, err := fixedRequestReferenceOrder(t, svc, userID, "disabled", channel, channelModel, 1, func() (int64, error) {
			t.Fatal("disabled reference billing must not measure reference video")
			return 0, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if order.AmountMicrocredits != 2_300_000 || order.ReferenceVideoBilled {
			t.Fatalf("disabled order = %#v", order)
		}
	})

	t.Run("enabled rejects unmeasured reference video on task path", func(t *testing.T) {
		svc, channel, channelModel := newFixedRequestReferenceFixture(t, true)
		measureErr := BadAuthRequest("第 1 个参考视频时长无法测量")
		if _, err := fixedRequestReferenceOrder(t, svc, testGroupUserID(svc), "unmeasured", channel, channelModel, 1, func() (int64, error) {
			return 0, measureErr
		}); !errors.Is(err, measureErr) {
			t.Fatalf("expected measure error, got %v", err)
		}
	})
}

func TestFixedRequestReferenceValidationAndAdminReprice(t *testing.T) {
	tier := model.ChannelModelPriceTier{
		BillingMode: "fixed_request", UnitPriceMicrocredits: 2_300_000,
		PriceConfigured: true, Enabled: true,
		CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 2_300_000},
	}
	if err := validateReferenceVideoTierPrices(false, []model.ChannelModelPriceTier{tier}); err != nil {
		t.Fatalf("disabled switch must not require ref price: %v", err)
	}
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err == nil || !strings.Contains(err.Error(), "按次价格档") {
		t.Fatalf("missing sale ref price must be rejected, got %v", err)
	}
	tier.ReferenceVideoUnitPriceMicrocredits = 200_000
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err == nil || !strings.Contains(err.Error(), "成本价") {
		t.Fatalf("missing cost ref price must be rejected, got %v", err)
	}
	tier.CostPricing.ReferenceVideoUnitPriceMicrocredits = 200_000
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err != nil {
		t.Fatalf("valid fixed_request ref tier rejected: %v", err)
	}

	svc, db, admin := seedRepricingModels(t)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "b").Updates(map[string]any{
		"capability": "video", "protocol": model.ChannelInterfaceNewAPIVideo, "reference_video_billing": true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "tier-b").Updates(map[string]any{
		"billing_mode": "fixed_request", "unit_price_microcredits": 2_300_000, "reference_video_unit_price_microcredits": 200_000,
		"cost_unit_price_microcredits": 2_300_000, "cost_reference_video_unit_price_microcredits": 200_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	newBase, newRef := int64(2_500_000), int64(300_000)
	updated, err := svc.RepriceAdminChannelModels(admin, "channel", []ChannelModelRepriceRequest{{
		ModelID: "b", PriceVersion: 1,
		PriceTiers: []ChannelModelTierRepriceRequest{{
			ID: "tier-b", PriceVersion: 1,
			Prices: map[string]*int64{"unitPriceMicrocredits": &newBase, "referenceVideoUnitPriceMicrocredits": &newRef},
		}},
	}})
	if err != nil || updated != 1 {
		t.Fatalf("RepriceAdminChannelModels() = %d err=%v", updated, err)
	}
	got, _ := svc.repo.ChannelModelByID("channel", "b")
	if got.PriceTiers[0].UnitPriceMicrocredits != newBase || got.PriceTiers[0].ReferenceVideoUnitPriceMicrocredits != newRef {
		t.Fatalf("repriced tier = %#v", got.PriceTiers[0])
	}
}
