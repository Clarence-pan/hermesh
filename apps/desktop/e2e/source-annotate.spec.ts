import { expect, test, type ElectronApplication, type Page } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import { launch, sessionList } from "./app";

const artifacts = process.env.HERMESH_SCREENS || "/opt/cursor/artifacts";

async function open(page: Page, title: string) {
  await (await sessionList(page)).getByText(title, { exact: true }).click();
  await expect(page.getByRole("heading", { name: title })).toBeVisible();
}

async function windowShot(app: ElectronApplication, name: string) {
  fs.mkdirSync(artifacts, { recursive: true });
  const png = await app.evaluate(async ({ BrowserWindow }) => {
    const win = BrowserWindow.getAllWindows()[0];
    return win ? (await win.capturePage()).toPNG().toString("base64") : "";
  });
  if (png) fs.writeFileSync(path.join(artifacts, `${name}.png`), Buffer.from(png, "base64"));
}

async function lastSend(page: Page) {
  return page.evaluate(() => (window as unknown as { __hermeshLastSend?: { text: string } }).__hermeshLastSend?.text ?? "");
}

function recordOf(text: string) {
  const i = text.lastIndexOf("[Source annotations v1]");
  expect(i).toBeGreaterThanOrEqual(0);
  const json = text.slice(text.indexOf("{", i));
  return JSON.parse(json) as { annotations: { path: string; line: number; ref: string; text: string; comment: string }[] };
}

async function openCode(page: Page, rel: string) {
  const panel = page.getByTestId("side-panel");
  const log = page.getByRole("log", { name: "对话" });
  const tag = log.locator(`[data-testid=file-tag][data-path="${rel}"]`).first();
  if (await tag.count()) await tag.click();
  else {
    if (!(await panel.getByTestId("file-tree").isVisible().catch(() => false))) {
      await panel.getByRole("button", { name: "显示或隐藏目录树" }).click();
    }
    const tree = panel.getByTestId("file-tree");
    const dir = rel.includes("/") ? rel.slice(0, rel.lastIndexOf("/")) : "";
    if (dir) {
      const folder = tree.locator(`.sft-row[data-path="${dir}"]`);
      if ((await folder.getAttribute("aria-expanded")) !== "true") await folder.click();
    }
    await tree.locator(`.sft-row[data-path="${rel}"]`).click();
  }
  await expect(panel.getByTestId("file-code")).toBeVisible();
  await expect(panel.locator(".sfp-path")).toContainText(rel.split("/").pop()!);
  return panel;
}

async function clickLine(page: Page, n: number) {
  const gutter = page.getByTestId("file-code").locator(".cm-lineNumbers .cm-gutterElement").filter({ hasText: new RegExp(`^${n}$`) });
  await expect(gutter.first()).toBeVisible();
  await gutter.first().click();
  await expect(page.getByTestId("source-annotate-pop")).toBeVisible();
}

async function saveComment(page: Page, text: string) {
  await page.getByTestId("source-annotate-comment").fill(text);
  await page.getByTestId("source-annotate-save").click();
  await expect(page.getByTestId("source-annotate-pop")).toHaveCount(0);
}

test("source line annotations: add and send, delete one of three, then cross-file collapse", async () => {
  test.setTimeout(180_000);
  const { app, page } = await launch();
  try {
    await open(page, "文件预览");
    const log = page.getByRole("log", { name: "对话" });
    await expect(page.getByTestId("source-annotate-tray")).toHaveCount(0);
    await expect(page.getByTestId("source-annotate-summary")).toHaveCount(0);

    // 1. 点行号、写评论、发送：payload 含相对路径、行号、快照和评论。
    await log.locator('[data-testid=file-tag][data-path="src/lines.txt"]').click();
    const panel = page.getByTestId("side-panel");
    await expect(panel.getByTestId("file-code")).toBeVisible();
    await expect(panel.locator(".sfp-path")).toHaveText("src/lines.txt");
    const line30 = panel.getByTestId("file-code").locator(".cm-lineNumbers .cm-gutterElement").filter({ hasText: /^30$/ });
    await line30.first().hover();
    await windowShot(app, "source-annotate-lines");
    await clickLine(page, 30);
    await saveComment(page, "把这行改成 thirty");
    await expect(page.getByTestId("source-annotate-card")).toHaveCount(1);
    await expect(page.getByTestId("source-annotate-card")).toContainText("src/lines.txt:30");
    await expect(page.getByTestId("source-annotate-card")).toContainText("line 30");
    await page.getByTestId("source-annotate-note").fill("把这行改成 thirty");
    await windowShot(app, "source-annotate-tray");
    await page.getByTestId("thread-composer-input").fill("请按这一处标注修改");
    await page.getByTestId("composer-submit-btn").click();
    await expect.poll(() => lastSend(page)).toContain("[Source annotations v1]");
    const first = recordOf(await lastSend(page));
    expect(await lastSend(page)).toContain("请按这一处标注修改");
    expect(first.annotations).toHaveLength(1);
    expect(first.annotations[0]).toMatchObject({ path: "src/lines.txt", line: 30, ref: "@src/lines.txt:30", text: "line 30", comment: "把这行改成 thirty" });
    await expect(log.getByTestId("source-annotate-sent")).toBeVisible({ timeout: 20_000 });
    await expect(log.locator(".um").last().getByTestId("source-annotate-sent-card")).toHaveCount(1);
    await expect(log.getByText("[Source annotations v1]")).toHaveCount(0);
    await windowShot(app, "source-annotate-sent");

    // 2. 加 3 条、删 1 条、发送剩下 2 条。
    await openCode(page, "src/lines.txt");
    await clickLine(page, 10);
    await saveComment(page, "保留第十行");
    await clickLine(page, 11);
    await saveComment(page, "删掉这一条");
    await clickLine(page, 12);
    await saveComment(page, "保留第十二行");
    await expect(page.getByTestId("source-annotate-card")).toHaveCount(3);
    await page.getByTestId("source-annotate-card").nth(1).getByTestId("source-annotate-remove").click();
    await expect(page.getByTestId("source-annotate-card")).toHaveCount(2);
    await expect(page.getByTestId("source-annotate-tray")).toContainText("src/lines.txt:10");
    await expect(page.getByTestId("source-annotate-tray")).toContainText("src/lines.txt:12");
    await expect(page.getByTestId("source-annotate-tray")).not.toContainText("src/lines.txt:11");
    await page.getByTestId("thread-composer-input").fill("只改剩下两处");
    await page.getByTestId("composer-submit-btn").click();
    await expect.poll(() => lastSend(page)).toContain("只改剩下两处");
    const second = recordOf(await lastSend(page));
    expect(second.annotations.map((a) => a.line)).toEqual([10, 12]);
    expect(second.annotations.map((a) => a.comment)).toEqual(["保留第十行", "保留第十二行"]);
    expect(second.annotations.every((a) => a.path === "src/lines.txt")).toBe(true);
    expect(second.annotations.map((a) => a.text)).toEqual(["line 10", "line 12"]);

    // 3. 跨文件标注，超过 3 条时收成「已添加 N 处标注」，发送后全部到达。
    await openCode(page, "src/lines.txt");
    await clickLine(page, 1);
    await saveComment(page, "第一行");
    await clickLine(page, 2);
    await saveComment(page, "第二行");
    await openCode(page, "docs/demo.js");
    await expect(page.getByTestId("side-panel").getByTestId("file-code")).toContainText("document.title");
    await clickLine(page, 1);
    await saveComment(page, "改脚本标题");
    await expect(page.getByTestId("source-annotate-card")).toHaveCount(3);
    await openCode(page, "src/lines.txt");
    await clickLine(page, 3);
    await saveComment(page, "第三行");
    await expect(page.getByTestId("source-annotate-summary")).toBeVisible();
    await expect(page.getByTestId("source-annotate-summary")).toContainText("已添加 4 处标注");
    await windowShot(app, "source-annotate-collapsed");
    await page.getByTestId("source-annotate-summary").click();
    await expect(page.getByTestId("source-annotate-card")).toHaveCount(4);
    await expect(page.getByTestId("source-annotate-tray")).toContainText("src/lines.txt:1");
    await expect(page.getByTestId("source-annotate-tray")).toContainText("docs/demo.js:1");
    await windowShot(app, "source-annotate-cross-file");
    await page.getByTestId("thread-composer-input").fill("跨文件一起改");
    await page.getByTestId("composer-submit-btn").click();
    await expect.poll(() => lastSend(page)).toContain("跨文件一起改");
    const third = recordOf(await lastSend(page));
    expect(third.annotations).toHaveLength(4);
    expect(third.annotations.map((a) => `${a.path}:${a.line}`)).toEqual(["src/lines.txt:1", "src/lines.txt:2", "docs/demo.js:1", "src/lines.txt:3"]);
    expect(third.annotations.map((a) => a.comment)).toEqual(["第一行", "第二行", "改脚本标题", "第三行"]);
    expect(third.annotations[2]?.text).toContain("document.title");
    await expect(log.locator(".um").last().getByTestId("source-annotate-sent-card")).toHaveCount(4);
    await windowShot(app, "source-annotate-cross-sent");
    fs.mkdirSync(artifacts, { recursive: true });
    fs.writeFileSync(path.join(artifacts, "source-annotate-payload.json"), JSON.stringify({ first, second, third }, null, 2));
  } finally {
    await app.close();
  }
});
