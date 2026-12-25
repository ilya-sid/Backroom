const { chromium, webkit, devices } = require("playwright");
const fs = require("fs"),
  assert = require("assert");
const base = process.env.BR_URL || "http://127.0.0.1:18787";
async function check(phone, full) {
  fs.mkdirSync(".work", { recursive: true });
  const browser = await (phone ? webkit : chromium).launch(
    phone
      ? process.env.BR_TEST_PROXY
        ? { proxy: { server: process.env.BR_TEST_PROXY } }
        : {}
      : { channel: "chrome" },
  );
  try {
    const ctx = await browser.newContext(
      phone
        ? {
            ...devices["iPhone 13"],
            ignoreHTTPSErrors: process.env.BR_SELF_SIGNED === "1",
            locale: "ru-RU",
          }
        : {
            viewport: { width: 1440, height: 940 },
            ignoreHTTPSErrors: process.env.BR_SELF_SIGNED === "1",
            locale: "ru-RU",
          },
    );
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => {
      console.log(e.stack);
      errors.push(e.message);
      console.log("error", e.message);
    });
    page.on("console", (e) => {
      if (e.type() === "error") console.log(e.text().slice(0, 120));
    });
    page.setDefaultTimeout(7500);
    const click = (a, v) =>
      page
        .locator('[data-a="' + a + '"]' + (v ? '[data-v="' + v + '"]' : ""))
        .first()
        .click();
    const close = () => page.keyboard.press("Escape");
    await page.goto(base);
    await page.fill(
      "[name=Password]",
      fs
        .readFileSync(process.env.BR_PASSWORD_FILE || ".work/pass", "utf8")
        .trim(),
    );
    await page.locator(".login button").click();
    await page.waitForSelector("#catalog .app");
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(600);
    console.log(
      phone ? "webkit" : "chrome",
      await page.evaluate(() => ({
        timing: performance.getEntriesByType("navigation")[0].loadEventEnd,
        w: innerWidth,
        scroll: document.body.scrollWidth,
        apps: document.querySelectorAll(".app").length,
        overflow: [...document.querySelectorAll(".tile")].map((e) => [
          e.id,
          e.clientWidth,
          e.querySelector(".content").scrollHeight -
            e.querySelector(".content").clientHeight,
        ]),
        font: document.fonts.check("14px JB"),
      })),
    );
    await page.screenshot({
      path: ".work/" + (phone ? "phone" : "desk") + ".png",
      fullPage: false,
    });
    if (process.argv.includes("--read-only-checks")) {
      const session = await page.request.get(base + "/api/session");
      assert.equal(session.status(), 200);
      await click("kuma");
      assert((await page.locator("dialog tbody tr").count()) > 0);
      await close();
      await click("settings");
      await click("pref", "layout");
      if (!phone) {
        await page
          .locator('[data-id="cpu"] .title')
          .dragTo(page.locator('[data-id="disk"] .title'));
        assert(
          (
            await page
              .locator("section.editable")
              .evaluateAll((a) => a.map((x) => x.dataset.id))
          ).indexOf("cpu") > 1,
        );
      }
      await click("cancelGrid");
      // Isolated browser response for long text, never send a test edit to production.
      await page.route("**/api/config", async (route) => {
        await route.fulfill({
          status: 200,
          json: route.request().postDataJSON(),
        });
      });
      await click("add");
      const title =
        "Ёжик в тумане — Очень длинное русское название приложения и файла.mkv <img src=x>";
      await page.fill("input[name=Name]", title);
      await page.fill("input[name=Local]", "http://example.test/Русский");
      await page.locator("#appForm .primary").click();
      await page.waitForSelector("#catalog .app[data-v^=custom-]");
      await page.fill("#search", "Ёжик");
      await page.waitForSelector("#catalog .app");
      assert.equal(await page.locator("#catalog .app").count(), 1);
      assert.equal(await page.locator("#catalog .app img").count(), 0);
      assert(
        await page.evaluate(() => document.body.scrollWidth <= innerWidth),
      );
      await page.unroute("**/api/config");
      await page.reload();
      await page.waitForSelector("#catalog .app");
      console.log("Read-only checks passed");
    }
    if (full) {
      for (const k of ["kuma", "system", "settings", "alerts", "power"]) {
        await click(k);
        await page.waitForSelector("dialog[open]");
        await close();
      }
      for (const k of [
        "cpu",
        "memory",
        "disk",
        "network",
        "tasks",
        "sessions",
        "navidrome",
        "qbittorrent",
      ]) {
        await click("detail", k);
        if (k === "tasks") {
          await click("processes");
          await page.waitForSelector("#rows td");
          await click("sort", "RAM");
        }
        await close();
      }
      await click("app", "jellyfin");
      await click("removal");
      assert(await page.locator("dialog .yellow").count());
      await close();
      await click("settings");
      await click("pref", "layout");
      await page.locator('[data-id="cpu"] select[name="H"]').selectOption("4");
      await click("down", "cpu");
      await click("saveGrid");
      await page.waitForSelector("#grid");
      await page.reload();
      await page.waitForSelector("#cpu");
      assert.equal(
        await page
          .locator("#cpu")
          .evaluate((e) => e.style.getPropertyValue("--h").trim()),
        "4",
      );
      await click("settings");
      await click("pref", "layout");
      await click("resetLayout");
      await click("saveGrid");
      await page.waitForSelector("#grid");
      for (const k of Object.keys(
        JSON.parse(fs.readFileSync("web/palettes.json")),
      ).reverse()) {
        await click("theme");
        await click("palette", k);
        await page.waitForFunction(
          (k) =>
            getComputedStyle(document.documentElement)
              .getPropertyValue("--bg")
              .trim() === k,
          JSON.parse(fs.readFileSync("web/palettes.json"))[k][0],
        );
        assert(
          await page.evaluate(() => document.body.scrollWidth <= innerWidth),
        );
      }
      for (const lang of ["en", "ru"]) {
        await click("settings");
        await page.selectOption("[name=Lang]", lang);
        await page.locator("#prefs .primary").click();
        await page.waitForFunction(
          (l) => document.documentElement.lang === l,
          lang,
        );
      }
      for (const w of [320, 375, 390, 430, 700, 768, 1024, 1280, 1440]) {
        await page.setViewportSize({ width: w, height: 820 });
        await page.waitForTimeout(100);
        assert(
          await page.evaluate(() => document.body.scrollWidth <= innerWidth),
          "width " + w,
        );
      }
      await page.waitForTimeout(500);
      await ctx.setOffline(true);
      await page.waitForTimeout(800);
      console.log("offline state", await page.locator("#health").innerText());
      await ctx.setOffline(false);
      await page.waitForTimeout(4000);
      await page.waitForSelector("#health .ok");
    }
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}
(async () => {
  for (const phone of [false, true])
    await check(phone, process.argv.includes("--full"));
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
