import { describe, expect, test } from "bun:test";
import { modelQuoteRequest } from "../src/lib/model-pricing";
import { missingReferenceInputError } from "../src/lib/model-selection";
import { pluginWorkflowCapabilityConfig } from "../src/lib/model-capabilities";
import { isVideoResult, resultMediaUrls } from "../src/pages/tasks/task-detail-modal";
import { defaultConfig, type AiConfig } from "../src/stores/use-config-store";

function miniMaxH3Config(): { config: AiConfig; model: string } {
    const base = pluginWorkflowCapabilityConfig("autodl-comfyui", {
        id: "minimax_h3_adl_int8",
        label: "MiniMax H3",
        providerId: "autodl-comfyui",
        capability: "video",
        parameters: [
            { name: "prompt", type: "string", required: true, mapping: "prompt" },
            { name: "ref_image_0", type: "string", required: true, role: "reference_image", maxItems: 9, mapping: "ref_image_0" },
            { name: "ref_audio_0", type: "string", required: false, role: "reference_audio", maxItems: 3, mapping: "ref_audio_0" },
            { name: "duration", type: "integer", min: 1, max: 15, default: 5, mapping: "duration" },
            { name: "resolution", type: "string", values: ["480p竖", "768p竖", "480p横", "768p横", "480p(1:1)", "768p(1:1)"], default: "768p竖", mapping: "resolution" },
        ],
        defaults: { duration: 5, resolution: "768p竖" },
    })!;
    const capabilityConfig = {
        ...base,
        video: {
            ...base.video!,
            defaultOperation: "image_to_video",
            operations: ["image_to_video", "reference_to_video"],
            references: {
                ...base.video!.references,
                minImages: 1,
                maxImages: 9,
                maxVideos: 0,
                maxAudios: 3,
            },
        },
    };
    const model = "CHANNEL_000004::minimax_h3_adl_int8";
    const config: AiConfig = {
        ...defaultConfig,
        model,
        videoModel: model,
        videoSeconds: "2",
        vquality: "480p横",
        channels: [
            {
                id: "CHANNEL_000004",
                name: "系统模型",
                baseUrl: "/api/CHANNEL_000004",
                apiKey: "system",
                apiFormat: "openai",
                interfaceType: "autodl-comfyui",
                scope: "system",
                enabled: true,
                models: ["minimax_h3_adl_int8"],
                modelCosts: [
                    {
                        model: "minimax_h3_adl_int8",
                        displayName: "MiniMax H3",
                        capability: "video",
                        protocol: "autodl-comfyui",
                        pricePolicy: "channel",
                        billingMode: "per_second",
                        unitPriceMicrocredits: 40000,
                        capabilityConfig,
                        logicalPriceTiers: [
                            {
                                selector: { vquality: "480p横" },
                                resolution: "480p横",
                                videoSeconds: 0,
                                billingMode: "per_second",
                                unitPriceMicrocredits: 40000,
                                inputTokenPriceMicrocredits: 0,
                                outputTokenPriceMicrocredits: 0,
                                cachedTokenPriceMicrocredits: 0,
                            },
                            {
                                selector: { vquality: "768p竖" },
                                resolution: "768p竖",
                                videoSeconds: 0,
                                billingMode: "per_second",
                                unitPriceMicrocredits: 50000,
                                inputTokenPriceMicrocredits: 0,
                                outputTokenPriceMicrocredits: 0,
                                cachedTokenPriceMicrocredits: 0,
                            },
                        ],
                    },
                ],
            },
        ],
    };
    return { config, model };
}

describe("AutoDL MiniMax H3 验收修复回归", () => {
    test("缺少必填参考图时跳过注定 400 的报价请求，挂图后发送 image_to_video", () => {
        const { config, model } = miniMaxH3Config();
        const emptyInput = { textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 };
        expect(modelQuoteRequest(config, model, "video", { capability: "video", input: emptyInput })).toBeUndefined();

        const withImage = { textCount: 1, imageCount: 1, videoCount: 0, audioCount: 0, characterCount: 0 };
        const quote = modelQuoteRequest(config, model, "video", { capability: "video", input: withImage });
        expect(quote).toMatchObject({
            channelId: "CHANNEL_000004",
            modelKey: "minimax_h3_adl_int8",
            intent: {
                capability: "video",
                operation: "image_to_video",
                inputs: { image: 1, video: 0, audio: 0 },
            },
        });
    });

    test("通用检查 minImages >= 1 在未挂图时给出明确提示，挂图后放行", () => {
        const { config, model } = miniMaxH3Config();
        expect(missingReferenceInputError(config, model, "video", { textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0, characterCount: 0 })).toBe("MiniMax H3 需要至少 1 张参考图");
        expect(missingReferenceInputError(config, model, "video", { textCount: 1, imageCount: 1, videoCount: 0, audioCount: 0, characterCount: 0 })).toBe("");
    });

    test("任务详情支持提取站内 /api/resources/*/file 本地转存媒体路径并去重", () => {
        const resultJson = JSON.stringify({
            mode: "video",
            video: {
                url: "/api/resources/8a4a9c9272272a09f0e7c75900268d9e/file",
                dataUrl: "/api/resources/8a4a9c9272272a09f0e7c75900268d9e/file",
                mimeType: "video/mp4",
            },
        });
        const urls = resultMediaUrls(resultJson);
        expect(urls).toEqual(["/api/resources/8a4a9c9272272a09f0e7c75900268d9e/file"]);
        expect(isVideoResult(urls[0]!, "canvas_video")).toBe(true);
    });
});
