// Balu per contact, the wallpaper a new user gets, and the picture on the locked screen.
import { expect, test, type Page } from "@playwright/test";
import { bob, carol, dora, emit, people, start } from "./people";
import type { Stub } from "./stub";

const row = (p: Page, name: RegExp) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name });
const face = (p: Page, name: RegExp) =>
  row(p, name).locator(".presence").evaluate((e) => ({ src: e.querySelector("img")!.src, tint: (e as HTMLElement).style.getPropertyValue("--tint"), paint: getComputedStyle(e.querySelector("img")!).backgroundColor }));

test("each contact has a Balu of their own, the same online, offline and after a rename", async ({ page }) => {
  await start(page, { contacts: people });
  const [c, d] = [await face(page, /Carol/), await face(page, /Dora/)]; // both offline
  expect(c.src + c.tint).not.toBe(d.src + d.tint);
  expect(await row(page, /Dora/).locator("img").evaluate((i) => (i as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  await emit(page, { type: "contact.presence", short: dora.short, online: true });
  await expect(row(page, /Dora/).locator(".presence")).not.toHaveClass(/away/);
  const on = await face(page, /Dora/);
  expect([on.src, on.tint]).toEqual([d.src, d.tint]);
  expect(on.paint).not.toBe(d.paint);
  await row(page, /Dora/).click();
  await expect(page.locator(".conv-head .presence img")).toHaveAttribute("src", new URL(d.src).pathname);
  await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: "Rename" }).click();
  await page.getByRole("dialog").getByRole("textbox").fill("Theodora");
  await page.getByRole("dialog").getByRole("button", { name: "Save" }).click();
  const renamed = await face(page, /Theodora/);
  expect([renamed.src, renamed.tint]).toEqual([d.src, d.tint]);
  // Anyone can have any portrait: never where identity is checked.
  await page.getByRole("button", { name: /Verified/ }).click();
  await expect(page.getByRole("dialog").locator(".presence")).toHaveCount(0);
});

test("a wallpaper from the start, and none for whoever chose none", async ({ page, context }) => {
  const paint = (p: Page) => p.locator(".log-wrap").evaluate((e) => getComputedStyle(e).backgroundImage);
  await start(page, { contacts: [bob, carol] });
  await row(page, /Bob/).click();
  expect(await paint(page)).toContain("data:image/svg+xml");
  await page.emulateMedia({ contrast: "more" });
  expect(await paint(page)).toBe("none");
  const p = await context.newPage();
  await start(p, { contacts: [bob, carol], settings: { wallpaper: "none" } });
  await row(p, /Bob/).click();
  expect(await paint(p)).toBe("none");
});

test("the locked screen: a big Balu, who brings the key while it opens", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 600 });
  await start(page, { protect: true, info: { protection: "key_missing" } });
  const balu = page.locator(".scene img");
  await expect(balu).toHaveAttribute("src", /belu-lock/);
  const box = (await balu.boundingBox())!;
  expect(Math.min(box.width, box.height)).toBeGreaterThan(250);
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(balu).toHaveAttribute("src", /belu-key/);
  await page.evaluate(() => (window as unknown as { stub: Stub }).stub.answerUnlock!({ ok: false, locked: true }));
  await expect(balu).toHaveAttribute("src", /belu-lock/);
  // Small windows: the whole picture stays in its frame.
  for (const [width, height] of [[320, 480], [480, 640], [560, 400]]) {
    await page.setViewportSize({ width, height });
    const [f, b] = [(await page.locator(".scene").boundingBox())!, (await balu.boundingBox())!];
    expect(b.y, `${width}`).toBeGreaterThanOrEqual(f.y);
    expect(b.y + b.height, `${width}`).toBeLessThanOrEqual(f.y + f.height);
  }
});

test("first run: Balu beside the words, above them in a narrow window, and one step is one screen", async ({ page }) => {
  for (const [width, height] of [[1000, 700], [360, 640]]) {
    await page.setViewportSize({ width, height });
    await start(page, { contacts: [], settings: { onboarded: false } });
    for (const [title, action, balu] of [["Welcome to Beluga", "Continue", /belu-singing/], ["Add your first friend", "Invite a friend", /belu-signal/]] as const) {
      const words = (await page.getByRole("heading", { name: title }).boundingBox())!;
      const scene = (await page.locator(".scene").boundingBox())!;
      if (width > 700) expect(scene.x + scene.width, title).toBeLessThanOrEqual(words.x);
      else expect(scene.y + scene.height, title).toBeLessThanOrEqual(words.y);
      await expect(page.locator(".scene img")).toHaveAttribute("src", balu);
      await expect(page.getByRole("button", { name: action })).toBeInViewport({ ratio: 1 }); // no scrolling to go on
      if (action === "Continue") await page.getByRole("button", { name: action }).click();
    }
  }
});

test("you choose a Balu and a colour; a contact's new Balu shows at once", async ({ page }) => {
  await start(page, { contacts: [bob, carol] });
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("tab", { name: "You" }).click();
  const poses = page.getByRole("radiogroup", { name: "Balu" });
  await poses.getByRole("radio", { name: "captain" }).click();
  await expect(poses.getByRole("radio", { name: "captain" })).toHaveAttribute("aria-checked", "true");
  await page.getByRole("radiogroup", { name: "Colour" }).getByRole("radio", { name: "Colour 3" }).click();
  await expect(page.getByRole("radiogroup", { name: "Colour" }).getByRole("radio", { name: "Colour 3" })).toHaveAttribute("aria-checked", "true");
  await expect(page.locator(".face-big img")).toHaveAttribute("src", /captain/);
  await expect(page.getByRole("button", { name: "Use a photo…" })).toBeVisible();
  const size = await poses.locator(".presence").first().evaluate((e) => e.getBoundingClientRect().width);
  expect(size).toBeLessThan(60); // a choice, not a poster
  await page.screenshot({ path: "test-results/page/face-picker.png" });
  await page.keyboard.press("Escape");
  await emit(page, { type: "contact.updated", contact: { ...bob, name: "Bobby", portrait: "party-4" } });
  await expect(row(page, /Bobby/).locator("img")).toHaveAttribute("src", /party/);
});
