// Captures the README screenshots from the running local simulation.
import { chromium } from "@playwright/test";
const dir = "../../docs/media";
const origin = "http://127.0.0.1:8080";
const browser = await chromium.launch({
  args: ["--enable-unsafe-swiftshader"],
});
const page = await browser.newPage({
  viewport: { width: 1440, height: 900 },
  deviceScaleFactor: 1.5,
});
const click = (name) =>
  page.getByRole("button", { name, exact: true }).first().click();
const shot = (name) => page.screenshot({ path: `${dir}/${name}.png` });
try {
  await page.goto(origin);
  await page.locator(".scene canvas").waitFor();
  await click("Digital twin");
  await click("Toggle labels");
  await page.waitForTimeout(4000);
  await shot("twin");
  await click("Factory overview");
  await page.locator(".list button").nth(7).click();
  await page.waitForTimeout(3500);
  await shot("machine");
  await page.keyboard.press("Escape");
  await click("AI intelligence");
  await page
    .getByLabel("Question", { exact: true })
    .fill("Which machine used the most power in the last hour?");
  await click("Ask");
  await page.getByText("get_telemetry_summary").first().waitFor();
  await page.waitForTimeout(1500);
  await shot("assistant");
  await click("Resilience lab");
  await click("Run all scenarios");
  for (const id of ["A", "B", "C", "D", "E", "F"])
    await page
      .locator(`[data-scenario="${id}"]`)
      .filter({ hasText: "passed" })
      .waitFor({ timeout: 120000 });
  await page.locator('[data-scenario="F"]').scrollIntoViewIfNeeded();
  await page.waitForTimeout(800);
  await shot("resilience");
  await click("Observability");
  await page.evaluate(() => scrollTo(0, 0));
  await page.waitForTimeout(2500);
  await shot("observability");
} finally {
  await page.request.post(origin + "/restore").catch(() => {});
  await browser.close();
}
