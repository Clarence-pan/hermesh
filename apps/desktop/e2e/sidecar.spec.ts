import { expect, test } from "@playwright/test";
import { launch, pickFrom, snap, sessionList } from "./app";

// 只读旁路：右侧多 Tab，不进左侧列表；手动旁路先停着，进展总结立刻开跑。
test("read-only sidecar opens idle tabs beside the session and keeps them off the task list", async () => {
  const { app, page } = await launch();
  try {
    await (await sessionList(page)).getByText("写 hello", { exact: true }).click();
    await expect(page.getByRole("heading", { name: "写 hello" })).toBeVisible();

    await pickFrom(page.getByTestId("toolbar-more-btn"), page.getByRole("menuitem", { name: "只读旁路" }));
    const panel = page.getByTestId("sidecar-panel");
    await expect(panel).toBeVisible({ timeout: 20_000 });
    await expect(page.getByRole("heading", { name: "写 hello" })).toBeVisible();
    await expect(panel.getByRole("tab")).toHaveCount(1);
    await expect(panel.getByTestId("sidecar-pending-prompt")).toBeVisible();
    await expect(panel.getByTestId("sidecar-stop")).toHaveCount(0);
    await expect(panel.getByTestId("sidecar-composer")).toHaveValue("");
    await expect((await sessionList(page)).getByText("只读：写 hello")).toHaveCount(0);
    await snap(page, "sidecar-idle");

    await panel.getByTestId("sidecar-composer").fill("echo-prompt");
    await panel.getByTestId("sidecar-send").click();
    await expect(panel.getByTestId("sidecar-pending-prompt")).toHaveCount(0);
    await expect(panel.getByRole("log", { name: "对话" })).toContainText("This is a read-only fork of the current conversation", { timeout: 30_000 });
    await expect(panel.getByRole("log", { name: "对话" })).toContainText("echo-prompt");

    // 从 ⋯ 菜单打开进展总结；顶栏没有常驻按钮。
    await expect(page.getByTestId("toolbar-progress-btn")).toHaveCount(0);
    await pickFrom(page.getByTestId("toolbar-more-btn"), page.getByRole("menuitem", { name: "快速总结进展" }));
    await expect(panel.getByRole("tab")).toHaveCount(2, { timeout: 20_000 });
    await expect(panel.getByRole("tab", { selected: true })).toContainText("进展：写 hello");
    await expect(panel.getByRole("log", { name: "对话" })).toContainText("Please summarize the current progress", { timeout: 30_000 });
    await expect((await sessionList(page)).getByText("进展：写 hello")).toHaveCount(0);
    await snap(page, "sidecar-progress-tab");

    await panel.getByRole("tab").first().click();
    await expect(panel.getByRole("tab", { selected: true })).toContainText("只读：写 hello");
    await panel.getByRole("button", { name: "关闭 进展：写 hello" }).click();
    await expect(panel.getByRole("tab")).toHaveCount(1);

    await panel.getByTestId("sidecar-hide").click();
    await expect(panel).toHaveCount(0);
    await page.getByTestId("toolbar-sidecar-btn").click();
    await expect(page.getByTestId("sidecar-panel")).toBeVisible();
    await snap(page, "sidecar-reopened");
  } finally {
    await app.close();
  }
});
