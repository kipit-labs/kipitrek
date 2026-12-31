import { expect, test, type Page } from "@playwright/test";

import { gpxFile, offline } from "./fixtures";

let errors: string[];
test.beforeEach(async ({ page, context }) => {
  errors = [];
  page.on("pageerror", (e) => {
    // WebKit's word for requests a navigation cuts short, as in fixtures.ts.
    if (!/due to access control checks\.$/.test(e.message)) errors.push(e.message);
  });
  await offline(context); // the map's services, as in the app's own tests
});
test.afterEach(() => expect(errors, "uncaught errors in the page").toEqual([]));

/** Opens the demo at path, once it has its hikes. The map needs WebGL, which Playwright's Firefox has none of. */
async function open(page: Page, lang: "en" | "fr", path = "hikes") {
  await page.goto(`${path}?lang=${lang}`);
  await expect(page.getByText(lang === "en" ? "Demo with made-up hikes" : "Démo avec des randonnées inventées")).toBeVisible({ timeout: 40_000 });
}

test("opens signed in on the map of its hikes, in the language asked for", async ({ page, browserName }) => {
  test.skip(browserName === "firefox", "no WebGL");
  await open(page, "fr", "");
  await expect(page.getByRole("region", { name: "Map" })).toBeVisible();
  await expect(page.getByText(/^\d\d randonnées$/).first()).toBeVisible();
  await expect(page.getByRole("link", { name: "Voir plus" })).toBeVisible();
});

test("shows how far it is while it downloads, and says when it can't start", async ({ page, browserName }) => {
  test.skip(browserName === "webkit", "Playwright can't hold a worker's request in WebKit");
  await page.route("**/server-*.bin", (route) => route.abort());
  await page.goto("hikes?lang=en");
  await expect(page.getByText("The demo couldn't start")).toBeVisible();
  await expect(page.getByRole("progressbar")).toBeHidden();
  await page.unroute("**/server-*.bin");
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/server-*.bin", async (route) => {
    await held;
    await route.continue();
  });
  await page.goto("hikes?lang=en");
  await expect(page.getByText("Getting the demo ready…")).toBeVisible();
  await expect(page.getByRole("progressbar")).toBeVisible();
  release();
  await expect(page.getByText("Demo with made-up hikes")).toBeVisible({ timeout: 40_000 });
});

test("a file dropped in it is a hike, and every page has something in it", async ({ page, isMobile, browserName }) => {
  await open(page, "en");
  const nav = async (name: string) => {
    if (isMobile && name !== "Activity") await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: new RegExp(`^${name}( \\(|$)`) }).click();
  };
  if (isMobile) await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("button", { name: "Import hikes" }).click();
  const dialog = page.getByRole("dialog", { name: "Import hikes" });
  await expect(dialog.getByText("your file stays in this tab")).toBeVisible();
  await dialog.locator("input[type=file]").setInputFiles(gpxFile("track.gpx"));
  await dialog.getByRole("button", { name: "Import 1" }).click();
  await expect(page.getByText("Imported 1 hike")).toBeVisible();
  await expect(dialog).toBeHidden();
  if (isMobile) await page.keyboard.press("Escape"); // More
  await page.getByRole("searchbox", { name: "Search hikes" }).fill("Col de la Croix");
  if (browserName !== "firefox") {
    await page.getByRole("link", { name: "Col de la Croix", exact: true }).filter({ visible: true }).click();
    await expect(page.getByText("2.0 km").first()).toBeVisible();
    await expect(page.getByText("Weather", { exact: true })).toBeHidden();
  }
  await nav("Stats");
  await expect(page.getByText("By year")).toBeVisible();
  await nav("Activity");
  await expect(page.getByRole("link", { name: "Tomás" }).first()).toBeVisible();
  await nav("Plan");
  await expect(page.getByText("the demo doesn't have")).toBeVisible();
});

test("an address of the app opens after a first visit, and the hikes download", async ({ page }) => {
  await open(page, "en");
  await page.goto("settings");
  const download = page.waitForEvent("download");
  await page.getByRole("link", { name: "Download", exact: true }).click({ timeout: 40_000 });
  expect(await (await download).failure()).toBeNull();
});

test("keeps passkeys for a real server", async ({ page }) => {
  await open(page, "en", "settings");
  await expect(page.getByText("Not in the demo: a passkey would stay on your device once this account is gone.")).toBeVisible();
});
