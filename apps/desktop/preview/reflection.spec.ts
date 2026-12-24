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
  await page.screenshot({ path: path.join(artifacts, "her-reflection-report-structured.png"), fullPage: true });
});
