package app

import (
	"math"

	"yingce/backend/internal/model"
)

// referenceVideoSeconds 按与 per_second 相同的向上取整口径将毫秒转换为整秒。
func referenceVideoSeconds(millis int64) int64 {
	if millis <= 0 {
		return 0
	}
	return (millis + 999) / 1000
}

// referenceVideoBilledSeconds 复用 per_second 的参考视频时长测量与预估逻辑，
// 返回总毫秒数和向上取整后的计费秒数。
func referenceVideoBilledSeconds(references referenceVideoUsage) (millis int64, seconds int64, err error) {
	millis, _, err = references.perSecondMillis()
	if err != nil {
		return 0, 0, err
	}
	return millis, referenceVideoSeconds(millis), nil
}

// fixedRequestReferenceCreditAmount 计算按次模型开启参考视频计费时的总额：
// (baseUnitPrice + refUnitPrice × refSeconds) × multiplierBPS / 10000（向上取整）。
func fixedRequestReferenceCreditAmount(baseUnitPrice int64, refUnitPrice int64, refSeconds int64, multiplierBPS int64) (int64, error) {
	if baseUnitPrice < 0 || refUnitPrice < 0 || refSeconds < 0 || multiplierBPS <= 0 {
		return 0, BadAuthRequest("积分计费参数无效")
	}
	if refSeconds > 0 && refUnitPrice > math.MaxInt64/refSeconds {
		return 0, BadAuthRequest("参考视频计费金额溢出")
	}
	refTotal := refUnitPrice * refSeconds
	if refTotal > math.MaxInt64-baseUnitPrice {
		return 0, BadAuthRequest("积分计费金额溢出")
	}
	totalBase := baseUnitPrice + refTotal
	if totalBase > (math.MaxInt64-9_999)/multiplierBPS {
		return 0, BadAuthRequest("积分计费金额溢出")
	}
	amount := (totalBase*multiplierBPS + 9_999) / 10_000
	if amount < 0 {
		return 0, BadAuthRequest("积分计费金额无效")
	}
	return amount, nil
}

// fixedRequestReferenceVideoAmount 按当前分组货币换算并计算按次+参考视频总价。
func fixedRequestReferenceVideoAmount(pricing groupPricing, tier *model.ChannelModelPriceTier, baseUnitPrice int64, referenceMillis int64) (int64, error) {
	if tier == nil || (tier.ReferenceVideoUnitPriceMicrocredits == 0 && tier.UnitPriceMicrocredits > 0) {
		return 0, BadAuthRequest("当前模型尚未配置带参考视频的价格，请联系管理员")
	}
	refUnitPrice, err := pricing.convertPrice(tier.ReferenceVideoUnitPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	return fixedRequestReferenceCreditAmount(baseUnitPrice, refUnitPrice, referenceVideoSeconds(referenceMillis), pricing.MultiplierBPS)
}

// fixedRequestReferenceVideoCost 计算按次+参考视频订单的内部成本（不叠加销售倍率）。
func fixedRequestReferenceVideoCost(cost model.CreditCostPricing, quantity int64, referenceMillis int64) (int64, error) {
	if quantity <= 0 {
		return 0, BadAuthRequest("积分成本数量无效")
	}
	if cost.UnitPriceMicrocredits > math.MaxInt64/quantity {
		return 0, BadAuthRequest("积分成本金额溢出")
	}
	return fixedRequestReferenceCreditAmount(cost.UnitPriceMicrocredits*quantity, cost.ReferenceVideoUnitPriceMicrocredits, referenceVideoSeconds(referenceMillis), 10_000)
}

// validateFixedRequestReferenceVideoTierPrices 校验按次价格档在开启参考视频计费时的价格和成本价完整性。
func validateFixedRequestReferenceVideoTierPrices(tier model.ChannelModelPriceTier) error {
	if tier.UnitPriceMicrocredits > 0 && tier.ReferenceVideoUnitPriceMicrocredits == 0 {
		return BadAuthRequest("已开启参考视频计费，请为按次价格档配置参考视频每秒价格")
	}
	if tier.CostPricing.Configured && tier.CostPricing.UnitPriceMicrocredits > 0 && tier.CostPricing.ReferenceVideoUnitPriceMicrocredits == 0 {
		return BadAuthRequest("已开启参考视频计费，请为按次价格档配置参考视频每秒成本价")
	}
	return nil
}
