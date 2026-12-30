#!/usr/bin/env node
/**
 * 爱创优（icy / ICY STUDIO）幂等品牌替换脚本
 *
 * 作用：
 *   把用户可见的品牌标识统一为「爱创优」（中文）、「icy」（英文 slug / i18n）与「ICY STUDIO」（侧栏字标）。
 *   脚本同时兼容从上游原版（影策 / open-ai-canvas / YINGCE STUDIO / Yingce / 영책）
 *   或从历史二开（红手印 / redith / REDITH STUDIO / 创优）出发，并且可重复运行（幂等，二次运行零 diff）。
 *
 * 同步上游后重跑步骤：
 *   1. git fetch upstream && git merge upstream/main   # 或 rebase 到最新上游
 *   2. node scripts/rebrand.mjs                      # 应用品牌替换（也可用 bun scripts/rebrand.mjs）
 *   3. node scripts/rebrand.mjs --check              # 校验受控范围已无未替换品牌词
 *   4. git diff                                      # 核对改动，运行测试后提交
 *
 * 常用参数：
 *   --dry-run        仅打印将修改的文件，不写入磁盘
 *   --check          检查模式：如有文件需要替换或疑似误替换词组则退出码为 1（不修改文件）
 *   --self-test      运行内置自测用例并退出
 *   --root <dir>     指定目标仓库根目录（默认当前脚本所在仓库根目录，便于隔离测试）
 *   -h, --help       显示本说明
 */
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const DEFAULT_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

/**
 * 明确清单：仅在这些文件中执行「影策 / 红手印 / 创优 -> 爱创优」替换。
 * 不在此清单且不在受控 glob 中的目录（如 plugin-packages/、scripts/provider-catalog/、
 * docs/design/、docs/content/docs/progress/、CHANGELOG.md、tools/newapi-video/ 等）不会被触碰。
 */
const EXPLICIT_CHINESE_BRAND_FILES = [
    "backend/agent-runtime/pi/agent-runtime.mjs",
    "backend/internal/app/appearance.go",
    "backend/internal/app/appearance_canvas.go",
    "backend/internal/app/appearance_live2d_test.go",
    "backend/internal/app/ark_portraits_test.go",
    "backend/internal/app/bridge_auth.go",
    "backend/internal/app/bridge_skill.go",
    "backend/internal/app/cloud_agent_tools_skills.go",
    "backend/internal/app/consumption_report_test.go",
    "backend/internal/app/drama_export.go",
    "backend/internal/app/payment_reconciliation.go",
    "backend/internal/app/protocol_plugins.go",
    "backend/internal/app/protocol_runtime_test.go",
    "backend/internal/app/wavespeed_image_edit_test.go",
    "backend/internal/auth/auth_registration_test.go",
    "backend/internal/auth/email_delivery_test.go",
    "backend/internal/auth/host.go",
    "backend/internal/auth/jimeng_adapter.go",
    "backend/internal/auth/jimeng_test.go",
    "backend/internal/auth/libtv_oauth.go",
    "backend/internal/auth/login_agreement_test.go",
    "backend/internal/auth/password_reset_test.go",
    "backend/internal/ecommerceskills/catalog.json",
    "backend/internal/emailtpl/code.go",
    "backend/internal/emailtpl/emailtpl_test.go",
    "backend/internal/handler/auth_oidc.go",
    "backend/internal/handler/openapi.yaml",
    "backend/internal/handler/site_index.go",
    "backend/internal/handler/site_index_test.go",
    "backend/internal/poselibrary/importer.go",
    "backend/internal/poselibrary/service.go",
    "backend/internal/protocol/haryai_test.go",
    "backend/internal/protocol/minimax_speech_test.go",
    "backend/internal/skills/seed/presets.json",
    "backend/internal/skills/seed/recommendations.json",
    "backend/internal/skills/skills_builtin.go",
    "web/index.html",
    "web/public/welcome/credits.html",
    "web/src/components/audio-settings-panel.tsx",
    "web/src/components/canvas/voice-library-drawer.tsx",
    "web/src/components/ui/base/select/select.tsx",
    "web/src/i18n/messages/areas/account/ja-JP.ts",
    "web/src/i18n/messages/areas/account/zh-CN.ts",
    "web/src/i18n/messages/areas/canvasA/ja-JP.ts",
    "web/src/i18n/messages/areas/canvasA/zh-CN.ts",
    "web/src/lib/canvas/agent-appearance.ts",
    "web/src/lib/canvas/canvas-node-clipboard.test.ts",
    "web/src/lib/canvas/canvas-node-clipboard.ts",
    "web/src/lib/canvas/jimeng-import.ts",
    "web/src/lib/creation/creative-agent-tools.ts",
    "web/src/lib/plugins/builtin/media-conversion.ts",
    "web/src/lib/plugins/builtin/user-feedback.ts",
    "web/src/lib/sidebar-checkin.ts",
    "web/src/pages/admin/pose-library/pose-library-page.tsx",
    "web/src/pages/admin/settings/appearance-settings-page.tsx",
    "web/src/pages/bridge/bridge-cli-docs-data.ts",
    "web/src/pages/bridge/bridge-cli-reference.tsx",
    "web/src/pages/bridge/bridge-usage-guide.tsx",
    "web/src/pages/bridge/bridge.css",
    "web/src/pages/bridge/index.tsx",
    "web/src/pages/canvas/components/jimeng-import-dialog.tsx",
    "web/src/pages/projects/studio/asset-transfer.tsx",
    "web/src/pages/welcome/story.ts",
    "web/src/services/drama-asset-import.ts",
    "web/src/services/jimeng-import-media.ts",
    "web/src/stores/use-appearance-store.ts",
    "web/src/styles/globals.css",
    "web/src/styles/unified-inputs.css",
    "web/src/types/canvas.ts",
    "web/test/appearance-bootstrap.test.ts",
    "web/test/jimeng-import.test.ts",
    "web/test/plugin-search.test.ts",
    "web/test/welcome-story.test.ts",
    "web/test/workspace-sidebar-checkin.test.ts",
    "web/test/fixtures/canvas-entry.harness.tsx",
    "web/test/fixtures/commands.golden.json",
    "web/test/fixtures/skills-user-access.harness.tsx",
    "README.md",
    "scripts/start-canvas.ps1",
    "scripts/launch-canvas.ps1",
    "scripts/start-local.ps1",
    "scripts/install-server.sh",
    "scripts/bridge/install.ps1",
    "scripts/bridge/install.sh",
    ".github/workflows/publish-images.yml",
];

/** 受控目录与扩展名：内置技能正文（不改目录名与 embed.go）以及对外文档。 */
const CONTROLLED_GLOBS = [
    { dir: "backend/builtin", extensions: new Set([".md", ".json"]) },
    { dir: "docs/content/docs/overview", extensions: new Set([".mdx"]) },
    { dir: "docs/content/docs/backend", extensions: new Set([".mdx"]) },
    { dir: "docs/content/docs/canvas", extensions: new Set([".mdx"]) },
    { dir: "docs/content/docs/plugins", extensions: new Set([".mdx"]) },
];

/** 按文件精确匹配的英文品牌 / slug / STUDIO / UA / i18n 规则。 */
const EXPLICIT_FILE_RULES = new Map([
    [
        "backend/internal/app/appearance.go",
        [
            [/defaultAppearanceBrandSlug = "(?:open-ai-canvas|redith|icy)"/g, 'defaultAppearanceBrandSlug = "icy"'],
        ],
    ],
    [
        "web/src/stores/use-appearance-store.ts",
        [
            [/brandSlug: "(?:open-ai-canvas|redith|icy)"/g, 'brandSlug: "icy"'],
            [/return "(?:YINGCE|REDITH|ICY) STUDIO";/g, 'return "ICY STUDIO";'],
        ],
    ],
    [
        "web/src/services/diagnostics/diagnostics-api.ts",
        [
            [/"(?:yingce|redith|icy)-diagnostics\.zip"/g, '"icy-diagnostics.zip"'],
        ],
    ],
    [
        "web/src/components/channel-headers-editor.tsx",
        [
            [
                /const DEFAULT_USER_AGENT = "(?:Yingce\/1\.0 \(\+https:\/\/github\.com\/ddcat-ai\/open-ai-canvas\)|icy\/1\.0)";/g,
                'const DEFAULT_USER_AGENT = "icy/1.0";',
            ],
        ],
    ],
    [
        "web/src/i18n/messages/areas/account/de-DE.ts",
        [[/storyLabel: "Die kreative Reise mit (?:Yingce|icy)"/g, 'storyLabel: "Die kreative Reise mit icy"']],
    ],
    [
        "web/src/i18n/messages/areas/account/en-US.ts",
        [[/storyLabel: "The (?:Yingce|icy) creative journey"/g, 'storyLabel: "The icy creative journey"']],
    ],
    [
        "web/src/i18n/messages/areas/account/fr-FR.ts",
        [[/storyLabel: "Le parcours créatif (?:Yingce|icy)"/g, 'storyLabel: "Le parcours créatif icy"']],
    ],
    [
        "web/src/i18n/messages/areas/account/ko-KR.ts",
        [[/storyLabel: "(?:영책|Yingce|icy) 창작 여정"/g, 'storyLabel: "icy 창작 여정"']],
    ],
    [
        "web/src/i18n/messages/areas/canvasA/de-DE.ts",
        [[/defaultAuthor: "(?:Yingce|icy)-Creator"/g, 'defaultAuthor: "icy-Creator"']],
    ],
    [
        "web/src/i18n/messages/areas/canvasA/en-US.ts",
        [[/defaultAuthor: "(?:Yingce|icy) creator"/g, 'defaultAuthor: "icy creator"']],
    ],
    [
        "web/src/i18n/messages/areas/canvasA/fr-FR.ts",
        [[/defaultAuthor: "Créateur (?:Yingce|icy)"/g, 'defaultAuthor: "Créateur icy"']],
    ],
    [
        "web/src/i18n/messages/areas/canvasA/ko-KR.ts",
        [[/defaultAuthor: "(?:Yingce|icy) 크리에이터"/g, 'defaultAuthor: "icy 크리에이터"']],
    ],
    [
        "web/src/pages/bridge/index.tsx",
        [
            [
                /<span className="bridge-sidebar-kicker">(?:YINGCE|ICY) BRIDGE<\/span>/g,
                '<span className="bridge-sidebar-kicker">ICY BRIDGE</span>',
            ],
        ],
    ],
    [
        "web/src/pages/welcome/index.tsx",
        [
            [
                /const github = "https:\/\/github\.com\/(?:ddcat-ai\/open-ai-canvas|huawuhen\/cyo-aicanvas)";/g,
                'const github = "https://github.com/huawuhen/cyo-aicanvas";',
            ],
        ],
    ],
    [
        "web/src/pages/welcome/contributors-card.tsx",
        [
            [
                /const githubContributors = "https:\/\/github\.com\/(?:ddcat-ai\/open-ai-canvas|huawuhen\/cyo-aicanvas)#贡献者与团队";/g,
                'const githubContributors = "https://github.com/huawuhen/cyo-aicanvas#贡献者与团队";',
            ],
        ],
    ],
]);

/** 避免在中文替换时误伤固定中文词组或必须保留原样的路径。 */
const PROTECTED_TOKENS = [
    ["摄影策略", "__REBRAND_KEEP_PHOTO_STRATEGY__"],
    ["影策短剧制作工作流/", "__REBRAND_KEEP_WORKFLOW_DIR_SLASH__"],
    ["影策中转", "__REBRAND_KEEP_YINGCE_RELAY__"],
];

/**
 * 通用子串保护：匹配“影策”时仅跳过前字为摄/电（摄影、电影）或后字为划/略的词组（如影策略、影策划、合影策划）。
 */
const SAFE_YINGCE_PATTERN = /(?<![摄电])影策(?![划略])/g;
const SAFE_CHUANGYOU_PATTERN = /(?<!爱)创优/g;
const SUSPICIOUS_AICHUANGYOU_PATTERN = /[摄电]爱创优|爱创优[划略]|爱爱创优/g;

function parseArgs(argv) {
    const options = { dryRun: false, check: false, selfTest: false, root: DEFAULT_ROOT };
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        if (arg === "--dry-run") options.dryRun = true;
        else if (arg === "--check") options.check = true;
        else if (arg === "--self-test") options.selfTest = true;
        else if (arg === "--root") {
            const next = argv[++i];
            if (!next) throw new Error("--root 需要目录参数");
            options.root = path.resolve(next);
        } else if (arg === "-h" || arg === "--help") {
            console.log(readFileSync(fileURLToPath(import.meta.url), "utf8").split("*/")[0]);
            process.exit(0);
        } else {
            throw new Error(`未知参数：${arg}`);
        }
    }
    return options;
}

function collectFilesInDir(root, relDir, extensions, out) {
    const absDir = path.join(root, relDir);
    if (!existsSync(absDir)) return;
    const entries = readdirSync(absDir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name));
    for (const entry of entries) {
        const relPath = path.posix.join(relDir, entry.name);
        if (entry.isDirectory()) {
            collectFilesInDir(root, relPath, extensions, out);
        } else if (entry.isFile() && extensions.has(path.posix.extname(entry.name))) {
            out.add(relPath);
        }
    }
}

function replaceChineseBrand(content) {
    // 修正历史 erkai 提交把“摄影策略”误替换成的“摄红手印略”
    let text = content.replaceAll("摄红手印略", "摄影策略");
    for (const [token, placeholder] of PROTECTED_TOKENS) {
        text = text.replaceAll(token, placeholder);
    }
    text = text.replace(SAFE_YINGCE_PATTERN, "爱创优");
    text = text.replaceAll("红手印", "爱创优");
    text = text.replace(SAFE_CHUANGYOU_PATTERN, "爱创优");
    for (const [token, placeholder] of PROTECTED_TOKENS) {
        text = text.replaceAll(placeholder, token);
    }
    return text;
}

function findSuspiciousAichuangyou(content) {
    return [...content.matchAll(SUSPICIOUS_AICHUANGYOU_PATTERN)].map((match) => match[0]);
}

function findSkippedProtectedYingce(content) {
    const results = [];
    const lines = content.split(/\r?\n/);
    for (let index = 0; index < lines.length; index++) {
        const line = lines[index];
        if (!line.includes("影策")) continue;
        let masked = line;
        for (const [token] of PROTECTED_TOKENS) {
            masked = masked.replaceAll(token, "\uE000".repeat(token.length));
        }
        const afterSafeReplace = masked.replace(SAFE_YINGCE_PATTERN, "爱创优");
        const matchIdx = afterSafeReplace.indexOf("影策");
        if (matchIdx === -1) continue;
        const trimmed = line.trim();
        let context = trimmed;
        if (trimmed.length > 100) {
            const start = Math.max(0, matchIdx - 30);
            const end = Math.min(line.length, matchIdx + 50);
            context = `${start > 0 ? "..." : ""}${line.slice(start, end).trim()}${end < line.length ? "..." : ""}`;
        }
        results.push({ line: index + 1, context });
    }
    return results;
}

function transformFile(relPath, content, enableChineseBrand) {
    let next = content;
    if (enableChineseBrand) {
        next = replaceChineseBrand(next);
    }
    const rules = EXPLICIT_FILE_RULES.get(relPath);
    if (rules) {
        for (const [pattern, replacement] of rules) {
            next = next.replace(pattern, replacement);
        }
    }
    return next;
}

function runSelfTests() {
    assert.equal(replaceChineseBrand("适合影策采用"), "适合爱创优采用");
    assert.equal(replaceChineseBrand("登录影策账号"), "登录爱创优账号");
    assert.equal(replaceChineseBrand("结合影策"), "结合爱创优");
    assert.equal(replaceChineseBrand("配合影策使用"), "配合爱创优使用");
    assert.equal(replaceChineseBrand("符合影策规范"), "符合爱创优规范");
    assert.equal(replaceChineseBrand("整合影策"), "整合爱创优");
    assert.equal(replaceChineseBrand("摄影策略"), "摄影策略");
    assert.equal(replaceChineseBrand("摄红手印略"), "摄影策略");
    assert.equal(replaceChineseBrand("电影策划"), "电影策划");
    assert.equal(replaceChineseBrand("影策略"), "影策略");
    assert.equal(replaceChineseBrand("影策划"), "影策划");
    assert.equal(replaceChineseBrand("合影策划"), "合影策划");
    assert.equal(replaceChineseBrand("影策短剧制作工作流/demo"), "影策短剧制作工作流/demo");
    assert.equal(replaceChineseBrand("影策中转"), "影策中转");
    assert.equal(replaceChineseBrand("影策"), "爱创优");
    assert.equal(replaceChineseBrand("欢迎使用影策工作台"), "欢迎使用爱创优工作台");
    assert.equal(replaceChineseBrand("红手印"), "爱创优");
    assert.equal(replaceChineseBrand("创优"), "爱创优");
    assert.equal(replaceChineseBrand("欢迎使用创优工作台"), "欢迎使用爱创优工作台");
    assert.equal(replaceChineseBrand("爱创优"), "爱创优");
    assert.equal(replaceChineseBrand("欢迎使用爱创优工作台"), "欢迎使用爱创优工作台");
    assert.equal(replaceChineseBrand(replaceChineseBrand("影策、红手印、创优、爱创优、摄影策略")), "爱创优、爱创优、爱创优、爱创优、摄影策略");

    const welcomeIndexInput = 'const github = "https://github.com/ddcat-ai/open-ai-canvas";';
    const welcomeIndexExpected = 'const github = "https://github.com/huawuhen/cyo-aicanvas";';
    assert.equal(transformFile("web/src/pages/welcome/index.tsx", welcomeIndexInput, false), welcomeIndexExpected);
    assert.equal(transformFile("web/src/pages/welcome/index.tsx", welcomeIndexExpected, false), welcomeIndexExpected);

    const contributorsInput = 'const githubContributors = "https://github.com/ddcat-ai/open-ai-canvas#贡献者与团队";';
    const contributorsExpected = 'const githubContributors = "https://github.com/huawuhen/cyo-aicanvas#贡献者与团队";';
    assert.equal(transformFile("web/src/pages/welcome/contributors-card.tsx", contributorsInput, false), contributorsExpected);
    assert.equal(transformFile("web/src/pages/welcome/contributors-card.tsx", contributorsExpected, false), contributorsExpected);

    const bridgeKickerInput = '<span className="bridge-sidebar-kicker">YINGCE BRIDGE</span>';
    const bridgeKickerExpected = '<span className="bridge-sidebar-kicker">ICY BRIDGE</span>';
    assert.equal(transformFile("web/src/pages/bridge/index.tsx", bridgeKickerInput, false), bridgeKickerExpected);
    assert.equal(transformFile("web/src/pages/bridge/index.tsx", bridgeKickerExpected, false), bridgeKickerExpected);

    const scriptPath = fileURLToPath(import.meta.url);
    const runCheckWithFiles = (files) => {
        const tmpRoot = mkdtempSync(path.join(tmpdir(), "rebrand-self-test-"));
        try {
            for (const [relPath, text] of Object.entries(files)) {
                const absPath = path.join(tmpRoot, relPath);
                mkdirSync(path.dirname(absPath), { recursive: true });
                writeFileSync(absPath, text, "utf8");
            }
            return spawnSync(process.execPath, [scriptPath, "--check", "--root", tmpRoot], { encoding: "utf8" });
        } finally {
            rmSync(tmpRoot, { recursive: true, force: true });
        }
    };

    for (const badToken of ["摄爱创优", "电爱创优", "爱创优划", "爱创优略", "爱爱创优"]) {
        const res = runCheckWithFiles({ "backend/builtin/test.md": `包含疑似词组：${badToken}` });
        assert.equal(res.status, 1, `期望 --check 检出 ${badToken} 并返回退出码 1`);
        assert.match(res.stderr, new RegExp(badToken));
    }

    const okRes = runCheckWithFiles({
        "backend/builtin/test.md": "适合爱创优采用；符合爱创优规范；登录爱创优账号；结合爱创优；摄影策略、电影策划、影策略、影策划、合影策划、影策短剧制作工作流/demo、影策中转、爱创优",
        "backend/builtin/protected-only.md": "摄影策略、影策短剧制作工作流/demo、影策中转",
        "web/src/pages/bridge/index.tsx": bridgeKickerExpected,
        "web/src/pages/welcome/index.tsx": welcomeIndexExpected,
        "web/src/pages/welcome/contributors-card.tsx": contributorsExpected,
    });
    assert.equal(okRes.status, 0, `期望合法文案与跳过保护词均通过 --check：${okRes.stderr}`);
    assert.match(okRes.stdout, /backend\/builtin\/test\.md:1/);
    assert.ok(!okRes.stdout.includes("protected-only.md"), "PROTECTED_TOKENS 不应出现在跳过保护词列表");

    const staleChuangyouRes = runCheckWithFiles({
        "backend/builtin/test.md": "欢迎使用创优工作台",
    });
    assert.equal(staleChuangyouRes.status, 1, "期望 --check 检出尚未替换为爱创优的创优文案");

    const staleBridgeRes = runCheckWithFiles({
        "web/src/pages/bridge/index.tsx": bridgeKickerInput,
    });
    assert.equal(staleBridgeRes.status, 1, "期望 --check 检出未替换的 /bridge 侧栏字标");

    const staleUrlRes = runCheckWithFiles({
        "web/src/pages/welcome/index.tsx": welcomeIndexInput,
    });
    assert.equal(staleUrlRes.status, 1, "期望 --check 检出未替换的欢迎页 GitHub 链接");

    console.log("[rebrand] 自测全部通过（replaceChineseBrand、幂等性、展示链接规则与 --check 检出）。");
}

function main() {
    const options = parseArgs(process.argv.slice(2));
    if (options.selfTest) {
        runSelfTests();
        return;
    }
    if (!existsSync(options.root) || !statSync(options.root).isDirectory()) {
        throw new Error(`根目录不存在：${options.root}`);
    }

    const chineseBrandTargets = new Set(EXPLICIT_CHINESE_BRAND_FILES);
    for (const glob of CONTROLLED_GLOBS) {
        collectFilesInDir(options.root, glob.dir, glob.extensions, chineseBrandTargets);
    }

    const allTargets = new Set([...chineseBrandTargets, ...EXPLICIT_FILE_RULES.keys()]);
    const sortedTargets = [...allTargets].sort();

    const changedFiles = [];
    const suspiciousFiles = [];
    const skippedProtected = [];
    const missingFiles = [];

    for (const relPath of sortedTargets) {
        const absPath = path.join(options.root, relPath);
        if (!existsSync(absPath)) {
            missingFiles.push(relPath);
            continue;
        }
        const original = readFileSync(absPath, "utf8");
        const updated = transformFile(relPath, original, chineseBrandTargets.has(relPath));
        if (updated !== original) {
            changedFiles.push(relPath);
            if (!options.dryRun && !options.check) {
                writeFileSync(absPath, updated, "utf8");
            }
        }
        if (options.check && chineseBrandTargets.has(relPath)) {
            const suspicious = findSuspiciousAichuangyou(original);
            if (suspicious.length > 0) {
                suspiciousFiles.push({ file: relPath, matches: [...new Set(suspicious)] });
            }
            for (const entry of findSkippedProtectedYingce(original)) {
                skippedProtected.push({ file: relPath, ...entry });
            }
        }
    }

    if (missingFiles.length > 0) {
        console.warn(`[rebrand] 跳过不存在的文件 (${missingFiles.length}): ${missingFiles.join(", ")}`);
    }

    if (options.check) {
        if (skippedProtected.length > 0) {
            console.log(`[rebrand] 以下 ${skippedProtected.length} 处受控文件中的“影策”因保护规则被跳过（仅供人工确认，不计为失败）：`);
            for (const entry of skippedProtected) {
                console.log(`  - ${entry.file}:${entry.line}  ${entry.context}`);
            }
        }
        if (changedFiles.length > 0 || suspiciousFiles.length > 0) {
            if (changedFiles.length > 0) {
                console.error(`[rebrand] 检查未通过：以下 ${changedFiles.length} 个文件仍包含待替换品牌标识：`);
                for (const file of changedFiles) console.error(`  - ${file}`);
            }
            if (suspiciousFiles.length > 0) {
                console.error(`[rebrand] 检查未通过：以下 ${suspiciousFiles.length} 个受控文件疑似存在“爱创优”误替换或重复替换词组：`);
                for (const entry of suspiciousFiles) {
                    console.error(`  - ${entry.file}: ${entry.matches.join(", ")}`);
                }
            }
            process.exit(1);
        }
        console.log(`[rebrand] 检查通过：共校验 ${sortedTargets.length - missingFiles.length} 个文件，零待替换项且无疑似误替换。`);
        return;
    }

    const action = options.dryRun ? "预计修改" : "已更新";
    console.log(`[rebrand] ${action} ${changedFiles.length} 个文件（共扫描 ${sortedTargets.length - missingFiles.length} 个目标文件）。`);
    for (const file of changedFiles) {
        console.log(`  - ${file}`);
    }
}

main();
