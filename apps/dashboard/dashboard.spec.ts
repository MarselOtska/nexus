import { test, expect } from "@playwright/test";
import { existsSync } from "node:fs";
const origin = "http://127.0.0.1:8080";
test.use({
  viewport: { width: 1440, height: 900 },
  launchOptions: { args: ["--enable-unsafe-swiftshader"] },
});
test.beforeEach(async ({ page }) => {
  if (process.env.LOCAL_DIST)
    await page.route(origin + "/**", async (route) => {
      const path = new URL(route.request().url()).pathname;
      const file = "dist" + (path === "/" ? "/index.html" : path);
      if (!path.includes("..") && existsSync(file))
        return route.fulfill({ path: file });
      await route.continue();
    });
});
test("factory, selection, lab and history", async ({ page }) => {
  test.setTimeout(90000);
  const errors: string[] = [];
  page.on("pageerror", (err) => errors.push(err.stack ?? err.message));
  await page.goto(origin);
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true }).first();
  await expect(page.getByText("Power demand")).toBeVisible();
  await expect(page.locator(".scene canvas")).toBeVisible();
  await button("Toggle labels").click();
  await expect(page.locator(".tag")).toHaveCount(10, { timeout: 20000 });
  await button("Toggle labels").click();
  await page.waitForTimeout(1400);
  await page.screenshot({ path: "test-results/overview.png" });
  await page.locator(".list button").first().click();
  await expect(page.getByLabel("Machine details")).toBeVisible();
  await page.keyboard.press("Escape");
  await button("Machine explorer").click();
  await page.getByPlaceholder("Search machines").fill("motor");
  await expect(page.locator("tbody tr")).toHaveCount(3);
  await button("Digital twin").click();
  await button("Top view").click();
  await button("Side view").click();
  await button("Toggle projection").click();
  await button("Reset camera").click();
  await button("AI intelligence").click();
  await button("Queue depth").click();
  await button("Last 30 minutes").click();
  await expect(page.getByText("Mean kW")).toBeVisible();
  await expect(page.getByText("isolation-forest")).toBeVisible();
  await page
    .getByLabel("Question", { exact: true })
    .fill("Which machine used the most power in the last hour?");
  await button("Ask").click();
  await expect(
    page.getByText("get_telemetry_summary", { exact: false }),
  ).toBeVisible();
  await button("Resilience lab").click();
  try {
    await button("Disconnect for 60s").click();
    await expect(page.locator("header .OFFLINE")).toBeVisible();
    await button("Inject thermal spike").click();
    await expect(page.getByText(/Observed .*1 warnings/)).toBeVisible({
      timeout: 8000,
    });
  } finally {
    await page.request.post(origin + "/restore");
  }
  await button("Replay latest batch").click();
  await button("Historical playback").click();
  await button("Play").click();
  await button("Pause").click();
  await button("Observability").click();
  await expect(page.getByText("Gateway health")).toBeVisible();
  await button("Factory overview").click();
  for (const [width, height] of [
    [1920, 1080],
    [768, 1024],
    [390, 844],
  ]) {
    await page.setViewportSize({ width, height });
    await page.waitForTimeout(500);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(width);
    await page.screenshot({ path: "test-results/view-" + width + ".png" });
  }
  expect(errors).toEqual([]);
});

test("all six resilience scenarios report verified outcomes", async ({
  page,
}) => {
  test.setTimeout(300000);
  await page.goto(origin);
  await page
    .getByRole("button", { name: "Resilience lab", exact: true })
    .first()
    .click();
  try {
    await page
      .getByRole("button", { name: "Run all scenarios", exact: true })
      .click();
    for (const id of ["A", "B", "C", "D", "E", "F"]) {
      await expect(page.locator(`[data-scenario="${id}"]`)).toHaveText(
        "passed",
        { timeout: 120000 },
      );
    }
  } finally {
    await page.request.post(origin + "/restore");
  }
});
test("no WebGL or external keys", async ({ page }) => {
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    Object.defineProperty(HTMLCanvasElement.prototype, "getContext", {
      value: function (type: string, ...args: unknown[]) {
        return type.startsWith("webgl")
          ? null
          : Reflect.apply(original, this, [type, ...args]);
      },
    });
  });
  await page.goto(origin);
  await expect(page.getByText(/WebGL unavailable/)).toBeVisible();
  await page.locator(".fallback button").first().click();
  await expect(page.getByLabel("Machine details")).toBeVisible();
});

test("dashboard recovers after a transport interruption", async ({ page }) => {
  await page.goto(origin);
  await expect(page.getByText("Power demand")).toBeVisible();
  await page.route("**/status", (route) => route.abort());
  await expect(page.getByRole("alert")).toContainText("interrupted");
  await page.unroute("**/status");
  await expect(page.getByRole("alert")).toHaveCount(0, { timeout: 10000 });
});

test("navigation visual baseline", async ({ page }) => {
  test.skip(
    process.platform !== "darwin",
    "Baseline captured on macOS Chromium",
  );
  await page.goto(origin);
  await expect(page.locator("aside")).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator("aside")).toHaveScreenshot("navigation.png", {
    animations: "disabled",
    maxDiffPixelRatio: 0.01,
  });
});
