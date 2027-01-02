import { expect, test } from "@playwright/test";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { launch, snap, sessionList } from "./app";

// Her and her team on the Mac (docs/her-team.md §14), on the fixture's world: this Mac with sessions in every
// state, all sent by the agent "bot", and Her on nowhere.

test("the window opens on Her's first run while she runs nowhere; Not Now makes New Session the start page, and her row brings her first run back", async () => {
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), "hmdesk-"));
  let { app, page } = await launch(undefined, { profile, start: true });
  const firstRun = () => page.getByRole("heading", { name: "选择 Her 在哪里运行" });
  const her = () => page.locator(".side-nav").getByRole("button", { name: /^Her/ });
  await expect(firstRun()).toBeVisible({ timeout: 30_000 });
  await expect(her()).toContainText("未启用");
  await page.getByRole("button", { name: "以后再说" }).click();
  await expect(page.getByTestId("thread-page")).toBeVisible();
  await app.close();

  // Next time, New Session: Not Now is kept on this Mac.
  ({ app, page } = await launch(undefined, { profile, start: true }));
  // The start page is picked once the owner's world is in: its sessions are listed, and it is still New Session.
  await expect(await sessionList(page)).toContainText("选颜色", { timeout: 30_000 });
  await expect(page.getByTestId("thread-page")).toBeVisible();
  await her().click();
  await expect(firstRun()).toBeVisible();
  await app.close();
});

test("the sidebar is New Session, Her and every session; hidden, it is gone and its toggle stays, with a dot while something there needs the owner", async () => {
  const { app, page } = await launch();
  await page.setViewportSize({ width: 1240, height: 800 });
  const sidebar = page.getByRole("complementary", { name: "边栏" });
  await expect(page.locator(".side-nav .nav-i")).toHaveText([/^新建/, /^Her/]);
  // No map of machines and agents: their settings are in Settings.
  await expect(page.getByRole("group", { name: "团队" })).toHaveCount(0);
  await expect(sidebar).not.toContainText("连接的 Agent");

  // The sessions are in the sidebar itself; one chosen shows beside it, marked in it.
  const list = page.getByRole("list", { name: "任务" });
  await expect(sidebar.getByRole("list", { name: "任务" })).toContainText("写 hello");
  const hello = list.getByRole("listitem").filter({ hasText: "写 hello" });
  await hello.click();
  await expect(page.getByRole("heading", { name: "写 hello" })).toBeVisible();
  await expect(hello).toHaveAttribute("aria-current", "true");
  await expect(page.locator(".slist")).toHaveCount(0);
  await snap(page, "sidebar-session");

  // Hidden, the sidebar is gone altogether and stays so from page to page; its toggle keeps its place after the
  // traffic lights, over the page's top band, and shows it again.
  const hide = page.getByRole("button", { name: "隐藏边栏" });
  const at = (await hide.boundingBox())!;
  await hide.click();
  await expect(sidebar).toHaveCount(0);
  const show = page.getByTestId("show-sidebar");
  const back = (await show.boundingBox())!;
  expect(Math.abs(back.x - at.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(back.y - at.y)).toBeLessThanOrEqual(1);
  await expect.poll(async () => Math.round((await page.locator(".content").boundingBox())!.x)).toBe(0);
  // The page's title starts after the toggle.
  expect((await page.getByTestId("thread-title").boundingBox())!.x).toBeGreaterThan(back.x + back.width);
  // As the iPhone's menu button does (docs/her-team.md §17): an orange dot, and the count in its name.
  await expect(show.locator(".side-float-dot")).toBeVisible();
  await expect(show).toHaveAccessibleName(/^显示边栏 · \d+ 项需要处理$/);
  await snap(page, "sidebar-hidden");
  await app.evaluate(({ Menu }) => Menu.getApplicationMenu()?.getMenuItemById("environments")?.click());
  await expect(page.getByRole("heading", { name: "环境", level: 1 })).toBeVisible();
  await expect(sidebar).toHaveCount(0);
  await show.click();
  await expect(sidebar).toBeVisible();
  await app.close();
});
