import { expect, test } from "@playwright/test";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fixture, launch, snap } from "./app";

// A Mac whose Hermesh is older than the app (docs/version-skew.md §8): this Mac's her acts as if it
// lacked bots/memory (HER_TEST_WITHOUT). Run by TestDesktopHerOlder. First a her from before her listed
// her methods: opening the memory says Hermesh there needs an update, never her's "unknown method". Then
// one that lists them, without bots/memory: the row says so before it is opened. Then her has it, and the
// open page loads the memory by itself.

/** Restarts this Mac's her as an update does: it stops, and hermeshd starts the program anew. */
async function restartHer(without: string) {
  fs.writeFileSync(fixture.herWithout!, without);
  if (!fixture.herSocket) throw new Error("Missing fixture Her socket");
  const sock = fixture.herSocket;
  await new Promise<void>((resolve, reject) => {
    const s = net.connect(sock);
    let got = "";
    s.on("connect", () => {
      s.write(JSON.stringify({ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocol_version: 2, client_info: { name: "e2e" } } }) + "\n");
      s.write(JSON.stringify({ jsonrpc: "2.0", id: 2, method: "server/shutdown" }) + "\n");
    });
    s.on("data", (d) => {
      got += d.toString();
      if (got.includes('"id":2')) s.end();
    });
    s.on("close", () => resolve());
    s.on("error", reject);
  });
}

test("Her: a Mac older than the app says it needs an update, and the page recovers once it has one", async () => {
  test.setTimeout(240_000);
  const { app, page } = await launch(fixture.socket, { profile: fs.mkdtempSync(path.join(os.tmpdir(), "hmdesk-")) });
  await page.locator(".side-nav").getByRole("button", { name: /^Her/ }).click();
  await page.getByRole("list", { name: "选择 Her 在哪里运行" }).getByRole("listitem").filter({ hasText: "这台 Mac" }).getByRole("button", { name: "开启 Her" }).click();
  await expect(page.getByText(/^你好，我是 .+，在 .+ 上为你做事/)).toBeVisible({ timeout: 120_000 });

  // A her that lists nothing: the row can't tell, and the page says what her's answer meant.
  const settings = page.getByRole("complementary", { name: "助手设置" });
  const memory = page.getByRole("complementary", { name: "记忆" });
  const row = settings.getByTestId("her-memory");
  await page.getByRole("button", { name: "助手设置", exact: true }).click();
  await settings.getByRole("tab", { name: "能力" }).click();
  await row.click();
  await expect(memory.getByTestId("needs-update")).toContainText("需要更新 Hermesh", { timeout: 30_000 });
  await expect(memory).toContainText("上的 Hermesh 版本较旧，还没有这项功能");
  await expect(memory).not.toContainText("unknown method");
  await snap(page, "her-older-memory");

  // One that lists its methods, without bots/memory: the Memory card says so before it is opened.
  await memory.getByRole("button", { name: "返回" }).click();
  await restartHer("bots/memory\nbots/set_sub_agent\n");
  await expect(row).toHaveAttribute("aria-label", /需更新/, { timeout: 60_000 });
  await snap(page, "her-older-row");

  // So does the sub-agents' model, on the Model page, instead of a menu that would change nothing.
  await settings.getByRole("tab", { name: "设置" }).click();
  await settings.getByTestId("her-model-page").click();
  const models = page.getByTestId("her-models-page");
  await expect(models.getByTestId("her-sub-agent-model")).toContainText("需更新");
  await expect(models.getByTestId("her-sub-agent-model").getByRole("button")).toHaveCount(0);
  await models.getByRole("button", { name: "返回" }).click();
  await settings.getByRole("tab", { name: "能力" }).click();

  // Updated: the open page loads the memory by itself.
  await row.click();
  await expect(memory.getByTestId("needs-update")).toBeVisible();
  await restartHer("");
  await expect(memory).toContainText("还没有记下什么", { timeout: 60_000 });
  await expect(memory.getByTestId("needs-update")).toHaveCount(0);
  await memory.getByRole("button", { name: "返回" }).click();
  await expect(row).toHaveAttribute("aria-label", "记忆，还没有");
  await app.close();
});
