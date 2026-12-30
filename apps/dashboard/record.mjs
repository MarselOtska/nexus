import { chromium } from "@playwright/test";
import { rename, mkdir } from "node:fs/promises";
const browser = await chromium.launch({
  args: ["--enable-unsafe-swiftshader"],
});
const dir = "../../docs/media";
await mkdir(dir, { recursive: true });
const size = { width: 1440, height: 900 };
const context = await browser.newContext({
  viewport: size,
  recordVideo: { dir, size },
});
const page = await context.newPage();
const origin = "http://127.0.0.1:8080";
const click = (name) =>
  page.getByRole("button", { name, exact: true }).first().click();
const hold = (t) => page.waitForTimeout(t);
try {
  await page.goto(origin);
  await page.locator(".scene canvas").waitFor();
  await hold(3500);
  await page.screenshot({ path: dir + "/overview.png" });
  await page.locator(".list button").nth(6).click();
  await hold(2100);
  await page.keyboard.press("Escape");
  await click("Resilience lab");
  await click("Disconnect for 60s");
  await hold(6500);
  await click("Restore link");
  await hold(4700);
  await click("Inject thermal spike");
  await hold(2000);
  await click("Factory overview");
  await hold(3200);
} finally {
  await page.request.post(origin + "/restore").catch(() => {});
  await context.close();
  await rename(await page.video().path(), dir + "/demo.webm");
  await browser.close();
}
