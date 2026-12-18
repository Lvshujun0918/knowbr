#!/usr/bin/env bun
/**
 * 知行桥 · 交互式界面冒烟测试
 *
 * 用真实浏览器（Bun 内置 Bun.WebView）把「上传报告 → 证据卡确认 → 对话诊断 →
 * 分层提示与修正 → 迁移测试 → 学习反馈 → 学习记录删除」点击一遍，并断言关键界面状态。
 * 它验证的是「按钮点了真的有反应」，而不是只看接口返回。
 *
 * 依赖：Bun ≥ 1.4（内置 WebView）；需要本机已安装 Chrome/Chromium。
 * 用法：
 *   cd web && pnpm build            # 先产出 web/dist
 *   cd ../server && go run .        # 另开终端启动服务
 *   bun scripts/ui-smoke.mjs http://127.0.0.1:8080
 * 若 Bun 找不到 Chrome，用 BUN_CHROME_PATH 指定可执行文件。
 */

const base = (process.argv[2] ?? "http://127.0.0.1:8080").replace(/\/$/, "");

const results = [];
function check(name, ok, extra = "") {
  results.push({ name, ok: !!ok, extra });
  console.log(`${ok ? "✅" : "❌"} ${name}${extra ? ` — ${extra}` : ""}`);
}

import { existsSync, readdirSync } from "node:fs";

/** 找一个可用的 Chrome/Chromium：先看环境变量，再按常见路径与 Playwright 缓存探测。 */
function findChrome() {
  const explicit = process.env.BUN_CHROME_PATH;
  if (explicit && existsSync(explicit)) return explicit;
  for (const p of [
    "/usr/bin/google-chrome-stable",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
    "/snap/bin/chromium",
  ]) {
    if (existsSync(p)) return p;
  }
  const cache = `${process.env.HOME}/.cache/ms-playwright`;
  if (existsSync(cache)) {
    for (const dir of readdirSync(cache)) {
      for (const rel of [
        "chrome-linux64/chrome",
        "chrome-linux/chrome",
        "chrome-headless-shell-linux64/chrome-headless-shell",
      ]) {
        const p = `${cache}/${dir}/${rel}`;
        if (existsSync(p)) return p;
      }
    }
  }
  return null;
}

const chromePath = findChrome();
const consoleMessages = [];
const view = new Bun.WebView({
  width: 1440,
  height: 1200,
  // 以 root 运行 Chrome 需要 --no-sandbox（常见于容器/CI）。
  backend: {
    type: "chrome",
    ...(chromePath ? { path: chromePath } : {}),
    argv: ["--no-sandbox", "--disable-dev-shm-usage"],
  },
  // 把页面控制台接到这里：界面报错不应该只在录屏里被发现。
  console: (type, ...args) => {
    if (type === "error" || type === "warning" || type === "warn") {
      consoleMessages.push(
        `${type}: ${args.map((a) => (typeof a === "string" ? a : JSON.stringify(a)?.slice(0, 200))).join(" ")}`,
      );
    }
  },
});
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const js = (code) => view.evaluate(code);
const bodyText = () => js("document.body.innerText");

async function waitFor(condJs, timeoutMs = 15000) {
  const t0 = Date.now();
  while (Date.now() - t0 < timeoutMs) {
    try {
      if (await js(`!!(${condJs})`)) return true;
    } catch {
      /* 导航过程中求值可能短暂失败，重试即可 */
    }
    await sleep(120);
  }
  return false;
}

/** 按可见文字点击按钮/链接（Vue 的 @click 会响应合成点击）。 */
async function clickText(text, scope = "button, a") {
  return await js(`(() => {
    const t = ${JSON.stringify(text)};
    const el = [...document.querySelectorAll(${JSON.stringify(scope)})]
      .find((e) => (e.textContent || "").trim().includes(t) && !e.disabled && e.offsetParent !== null);
    if (!el) return false;
    el.click();
    return true;
  })()`);
}

async function clickSelector(selector) {
  return await js(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el || el.disabled) return false;
    el.click();
    return true;
  })()`);
}

/** 给受 v-model 绑定的输入框赋值（必须走原生 setter + input 事件）。 */
async function setField(selector, value) {
  return await js(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return false;
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value").set.call(el, ${JSON.stringify(value)});
    el.dispatchEvent(new Event("input", { bubbles: true }));
    return true;
  })()`);
}

/** 构造一个本地 Markdown 报告文件并赋值给文件输入框。 */
async function uploadMarkdown(filename, content) {
  return await js(`(() => {
    const input = document.querySelector("#upload-file");
    if (!input) return false;
    const dt = new DataTransfer();
    dt.items.add(new File([${JSON.stringify(content)}], ${JSON.stringify(filename)}, { type: "text/markdown" }));
    input.files = dt.files;
    input.dispatchEvent(new Event("change", { bubbles: true }));
    return input.files.length === 1;
  })()`);
}

const contains = async (t) => (await bodyText()).includes(t);

const reportMarkdown = `# 社区花园土壤湿度调查

## 研究目标

了解小区内不同位置土壤湿度的差异。

## 调查方法

在 6 个采样点分别在早晨与傍晚测量，每个点测 3 次。

## 结果

| 采样点 | 早晨湿度 | 傍晚湿度 |
| --- | --- | --- |
| 北门花坛 | 38.2 | 31.5 |
| 中心草坪 | 45.0 | 36.8 |

## 局限

样本点较少，尚未考虑降雨影响。
`;

try {
  // 1. 首页
  await view.navigate(`${base}/`);
  check("首页加载", await waitFor(`document.body.innerText.includes("知行桥")`));
  check("首页展示覆盖范围面板", await contains("已覆盖的专项场景"));
  const coverageTags = await js(`document.querySelectorAll('.coverage-tags .tag').length`);
  check("覆盖范围标签来自服务端", coverageTags >= 3, `${coverageTags} 个标签`);
  check("首页已移除旧版填表入口", !(await contains("旧版填表")));

  // 1b. 演示模式：内置 PDF → 演示材料
  check("首页展示演示模式入口", await contains("体验演示模式"));
  check("点击「体验演示模式」", await clickText("体验演示模式"));
  check("跳转到上传页演示模式", await waitFor(`location.pathname === "/app" && location.search.includes("demo=1")`));
  check(
    "演示材料自动载入并生成证据卡",
    await waitFor(`document.body.innerText.includes("演示模式") && document.body.innerText.includes("解析出的证据卡") && document.querySelectorAll(".evidence-card").length > 0`, 15000),
  );
  check(
    "演示报告正文默认折叠",
    await waitFor(`document.body.innerText.includes("解析出的报告正文") && !!document.querySelector("details.report-details:not([open])")`),
  );
  check("演示模式默认载入三分类报告", await contains("校园报修工单优先级三分类实验报告"));
  check("演示模式提供内置 PDF 查看入口", await contains("查看内置 PDF"));
  check("切换到 RNN 演示报告", await clickText("切换到 RNN 报告"));
  check(
    "RNN 演示报告载入",
    await waitFor(`document.body.innerText.includes("基于字符级循环神经网络 LSTM 与 Vanilla RNN 的对比研究") && document.querySelectorAll(".evidence-card").length > 0`, 15000),
  );
  check("退出演示回到普通上传页", (await clickText("上传自己的报告")) && (await waitFor(`location.search === "" && document.body.innerText.includes("上传报告文件")`)));

  // 2. 首页 → 上传材料页
  await view.navigate(`${base}/`);
  check("点击「上传报告，开始学习诊断」", await clickText("上传报告，开始学习诊断"));
  check("跳转到上传材料页", await waitFor(`location.pathname === "/app"`));
  check("上传页加载", await waitFor(`document.body.innerText.includes("上传报告材料")`));

  // 3. 上传报告 → 解析证据卡 → 进入对话
  check("选择 Markdown 报告文件", await uploadMarkdown("soil_report.md", reportMarkdown));
  check("点击「上传并解析」", await clickText("上传并解析"));
  check("解析出证据卡", await waitFor(`document.body.innerText.includes("解析出的证据卡")`, 20000));
  check(
    "解析出的报告正文默认折叠",
    await waitFor(`document.body.innerText.includes("解析出的报告正文") && !!document.querySelector("details.report-details:not([open])")`),
  );
  check("点击「确认并进入对话」", await clickText("确认并进入对话"));
  check("跳转到对话页", await waitFor(`location.pathname.startsWith("/chat/")`, 15000));
  check("对话页展示首条说明与输入框", await waitFor(`document.body.innerText.includes("首条回复会作为你自己的实验解释")`));
  check("对话页左侧保留报告与证据卡", (await contains("项目与报告")) && (await contains("当前报告")));

  // 4. 首条回复触发学习诊断
  check(
    "填写首条实验解释",
    await setField(
      ".chat-composer textarea",
      "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5，说明早晨湿度更高。",
    ),
  );
  check("点击「发送」", await clickSelector(".composer-foot button"));
  check("出现学习诊断卡", await waitFor(`document.body.innerText.includes("学习诊断")`, 25000));
  check("诊断包含逐条主张与下一步", (await contains("追问：")) && (await contains("下一步：")));

  // 5. 三级提示与修正解释
  check(
    "点击「给我下一级提示（1 级）」",
    await waitFor(`[...document.querySelectorAll('button')].some((b) => (b.textContent || "").includes("给我下一级提示（1 级）"))`, 15000) &&
      (await clickText("给我下一级提示（1 级）")),
  );
  check("出现第 1 级提示卡", await waitFor(`document.body.innerText.includes("第 1 级提示")`, 15000));
  check(
    "切换到「提交修正解释」",
    await js(`(() => {
      const el = [...document.querySelectorAll('.composer-tab')].find((b) => (b.textContent || "").includes("提交修正解释"));
      if (!el) return false;
      el.click();
      return true;
    })()`),
  );
  check(
    "填写修正解释",
    await setField(
      ".chat-composer textarea",
      "我重新看了报告：早晨测量值整体高于傍晚，例如北门花坛 38.2 高于 31.5，所以我认为早晨湿度更高；但这个结论只基于 6 个采样点。",
    ),
  );
  check("点击「提交修正解释」发送", await clickSelector(".composer-foot button"));
  check("出现修正反馈卡", await waitFor(`document.body.innerText.includes("修正反馈")`, 15000));

  // 6. 迁移测试：作答前没有参考答案
  check("点击「进入迁移测试」", await clickText("进入迁移测试"));
  check("迁移题卡可见", await waitFor(`document.body.innerText.includes("迁移测试 ·")`, 20000));
  check("作答前不显示参考答案", !(await contains("参考答案与要点")));
  check("填写迁移题答案", await setField(".transfer-answer textarea", "我会重新核对样本量与测量条件，并说明这个结论只在当前调查范围内成立。"));
  check("点击「提交答案」", await clickText("提交答案"));
  check("出现迁移评分卡", await waitFor(`document.body.innerText.includes("迁移评分")`, 20000));
  check("作答后出现参考答案", await waitFor(`document.body.innerText.includes("参考答案与要点")`, 10000));

  // 7. 完成学习 → 学习摘要
  check("点击「完成本次学习」", await clickText("完成本次学习"));
  check("出现学习反馈卡", await waitFor(`document.body.innerText.includes("学习反馈") && document.body.innerText.includes("导出 Markdown")`, 20000));

  // 8. 学习记录：新记录出现在列表，并通过确认框删除一条
  await view.navigate(`${base}/records`);
  check(
    "学习记录页加载",
    await waitFor(`document.body.innerText.includes("还没有学习记录") || document.querySelectorAll("table tbody tr").length > 0`),
  );
  check("本次流程的记录出现在列表", await waitFor(`document.querySelectorAll("table tbody tr").length > 0`, 15000));
  const rowsBefore = await js(`document.querySelectorAll("table tbody tr").length`);
  check("记录列表有数据", rowsBefore > 0, `${rowsBefore} 条`);
  check("点击「删除」", await clickText("删除"));
  check("弹出删除确认框", await waitFor(`!!document.querySelector('[role="dialog"]')`, 8000));
  await js(`(() => {
    const dialog = document.querySelector('[role="dialog"]');
    const btn = dialog && [...dialog.querySelectorAll('button')].find((x) => (x.textContent || '').trim() === '删除');
    if (btn) btn.click();
    return !!btn;
  })()`);
  check(
    "删除后列表减少一行且计数同步",
    await waitFor(`document.querySelectorAll("table tbody tr").length === ${rowsBefore - 1}`, 12000),
  );

  // 9. 页面控制台不应出现报错
  check("页面控制台无报错", consoleMessages.length === 0, consoleMessages.slice(0, 3).join(" | "));
} catch (err) {
  check("执行未抛异常", false, String(err).slice(0, 300));
} finally {
  try {
    await view.close();
  } catch {
    /* 忽略关闭失败 */
  }
}

const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} 项通过`);
if (failed.length > 0) {
  console.log("未通过：" + failed.map((f) => f.name).join("、"));
  process.exit(1);
}
console.log("界面冒烟测试全部通过");
