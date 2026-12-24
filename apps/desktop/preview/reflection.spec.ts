import { expect, test } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";

const artifacts = process.env.HERMESH_REFLECT_SHOTS ?? "/opt/cursor/artifacts";

test("Her reflection workflow: scope, live stream, report copy", async ({ page }) => {
  fs.mkdirSync(artifacts, { recursive: true });
  await page.goto("/reflection.html");
  await expect(page.getByTestId("her-reflection-scope")).toBeVisible();
  await expect(page.getByTestId("her-reflection-all-envs")).toBeVisible();
  await expect(page.getByTestId("her-reflection-since-last")).toBeVisible();
  await page.getByTestId("her-reflection-since-date").check();
  await expect(page.getByTestId("her-reflection-date")).toBeVisible();
  await page.getByTestId("her-reflection-since-last").check();
  await page.screenshot({ path: path.join(artifacts, "her-reflection-scope.png"), fullPage: true });

  await page.getByTestId("her-reflection-start").click();
  await expect(page.getByTestId("her-reflection-stream")).toBeVisible();
  await expect(page.getByTestId("her-reflection-follow-input")).toBeVisible();
  await expect(page.getByTestId("her-reflection-stream")).toContainText("Scanning Her session logs");
  await page.getByTestId("her-reflection-follow-input").fill("重点看下工具调用失败和审批摩擦");
  await page.screenshot({ path: path.join(artifacts, "her-reflection-stream.png"), fullPage: true });
  await page.getByTestId("her-reflection-follow-send").click();

  await expect(page.getByTestId("her-reflection-report")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId("her-reflection-copy-all")).toBeVisible();
  await expect(page.getByTestId("her-reflection-md")).toContainText("Prioritized harness improvement suggestions");
  await page.screenshot({ path: path.join(artifacts, "her-reflection-report-markdown.png"), fullPage: true });

  await page.getByTestId("her-reflection-view-html").click();
  await expect(page.getByTestId("her-reflection-html")).toBeVisible();
  await page.screenshot({ path: path.join(artifacts, "her-reflection-report-html.png"), fullPage: true });

  await page.getByTestId("her-reflection-view-structured").click();
  await expect(page.getByTestId("her-reflection-copy-item-0")).toBeVisible();
  const first = page.getByTestId("her-reflection-sug-0");
  await expect(first.locator(".md")).toBeVisible();
  await expect(first).toContainText("Surface tool-failure clusters");
  await expect(first.locator("ul li")).toContainText(["Keep the tool name, error, and session id", "Do not retry the same command blindly"]);
  await expect(first.locator(".cblock")).toContainText("When a tool fails twice with the same error");
  await expect(page.getByTestId("her-reflection-sug-2").locator("blockquote")).toContainText("Advice only");
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.getByTestId("her-reflection-copy-item-0").click();
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  expect(copied).toContain("**Surface tool-failure clusters**");
  expect(copied).toContain("- Keep the tool name, error, and session id");
  expect(copied).toContain("```");
  expect(copied.includes("\n")).toBe(true);
  await page.setViewportSize({ width: 1100, height: 1280 });
  await page.getByTestId("her-reflection-sug-2").scrollIntoViewIfNeeded();
  await expect(page.getByTestId("her-reflection-sug-2")).toContainText("A failure that appears on only one machine");
  await page.screenshot({ path: path.join(artifacts, "her-reflection-report-structured.png"), fullPage: true });
});
