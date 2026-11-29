// Narrow windows and large text: every control can be reached, and nothing scrolls sideways (WCAG 1.4.10, 1.4.4).
import { expect, test, type Page } from "@playwright/test";
import { allKinds, bob, emit, people, start } from "./people";

const sizes = [[560, 400, "200%"], [480, 640, "100%"], [360, 640, "100%"], [360, 640, "200%"], [320, 640, "100%"], [320, 640, "125%"]] as const;
const soft = expect.soft;
test.describe.configure({ timeout: 45_000 });

/** Controls of a box that can't be brought into view, and how far the page goes sideways. */
const lost = (page: Page, box: string) =>
  page.evaluate((sel) => {
    const out: string[] = [];
    for (const root of document.querySelectorAll(sel))
      for (const e of root.querySelectorAll<HTMLElement>("button, input:not(.sr), textarea, select, a[href], summary")) {
        if (!e.checkVisibility()) continue;
        e.scrollIntoView({ block: "nearest", inline: "nearest" });
        const r = e.getBoundingClientRect();
        if (r.left < -1 || r.right > innerWidth + 1 || r.top < -1 || r.bottom > innerHeight + 1 || r.width < 8)
          out.push(`${e.getAttribute("aria-label") ?? e.textContent?.trim().slice(0, 30)} ${Math.round(r.left)}..${Math.round(r.right)} ${Math.round(r.top)}..${Math.round(r.bottom)}`);
      }
    // Nothing scrolls sideways but the contacts on top of a very narrow window.
    for (const e of document.querySelectorAll<HTMLElement>("#app *"))
      if (/auto|scroll/.test(getComputedStyle(e).overflowX) && e.scrollWidth > e.clientWidth + 1 && e.clientWidth && !e.matches(".sidebar, textarea"))
        out.push(`${e.className} goes sideways ${e.scrollWidth - e.clientWidth}`);
    const side = document.documentElement.scrollWidth - innerWidth;
    if (side > 0) out.push(`sideways ${side}`);
    return out;
  }, box);

for (const [width, height, text] of sizes) {
  const at = `${width}x${height} at ${text}`;
  const size = async (p: Page) => {
    await p.setViewportSize({ width, height });
    await p.evaluate((t) => (document.documentElement.style.fontSize = t), text);
    await p.waitForTimeout(250);
  };
  test(`the window: ${at}`, async ({ page }) => {
    await start(page, { contacts: people, history: { [bob.short]: allKinds() }, protect: true, info: { name: "Alice", short: "a", protection: "keyring", backup_made: false } });
    await size(page);
    soft(await lost(page, "#app"), "nothing open").toEqual([]);
    await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
    await page.locator("#draft").fill("some words");
    await page.waitForTimeout(250);
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/window-${width}-${text}.png` });
    soft(await lost(page, "#app"), "a chat, with the reminder").toEqual([]);
    await page.getByRole("button", { name: "Not now" }).click();
    await emit(page, { type: "file.offer", transfer: "t1", short: bob.short, name: "a file with a long name.zip", size: 5e7 });
    await page.waitForTimeout(250);
    soft(await lost(page, "#app"), "an offer").toEqual([]);
    const send = await page.getByRole("button", { name: "Send", exact: true }).boundingBox();
    soft(send && send.x + send.width <= width && send.y + send.height <= height, "the send button").toBe(true);
    soft((await page.locator("#draft").boundingBox())!.width, "room to write").toBeGreaterThanOrEqual(96);
    await page.getByRole("button", { name: "More" }).click();
    soft(await lost(page, ".menu"), "the menu").toEqual([]);
  });

  test(`dialogs: ${at}`, async ({ page }) => {
    await start(page, { contacts: people, history: { [bob.short]: allKinds() }, protect: true, info: { name: "Alice", short: "a", protection: "none", backup_made: false } });
    await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
    await size(page);
    const menu = (item: string) => async () => {
      await page.getByRole("button", { name: "More" }).click();
      await page.getByRole("menuitem", { name: item }).click();
    };
    const all: [string, () => Promise<void>][] = [
      ["Invite", () => page.getByRole("button", { name: "Invite", exact: true }).click()],
      ["Add", () => page.getByRole("button", { name: "Add contact" }).click()],
      ["Verify", () => page.getByRole("button", { name: /Verified/ }).first().click()],
      ["Rename", menu("Rename")],
      ["Remove", menu("Remove")],
      ["Settings", () => page.getByRole("button", { name: "Settings" }).click()],
    ];
    for (const [name, show] of all) {
      await show();
      await page.waitForTimeout(250);
      soft(await lost(page, "dialog[open]"), name).toEqual([]);
      if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/${name}-${width}-${text}.png` });
      if (name === "Settings") {
        for (const tab of ["You", "Nearby", "Protection", "About"]) {
          await page.getByRole("tab", { name: tab }).click();
          soft(await lost(page, "dialog[open]"), tab).toEqual([]);
        }
        await page.getByRole("tab", { name: "Appearance" }).click();
        await page.getByRole("button", { name: "Make your own theme" }).click();
        await page.waitForTimeout(250);
        soft(await lost(page, "dialog[open]:last-of-type"), "the editor").toEqual([]);
        if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/editor-${width}-${text}.png` });
        await page.keyboard.press("Escape");
        await page.waitForTimeout(150);
      }
      await page.keyboard.press("Escape");
      await expect(page.locator("dialog")).toHaveCount(0);
    }
  });

  test(`first run and locked: ${at}`, async ({ context }) => {
    for (const protection of ["none", "key_missing"]) {
      const p = await context.newPage();
      await start(p, { contacts: [], protect: true, settings: { onboarded: false }, info: { name: "", short: "a", protection } });
      await size(p);
      soft(await lost(p, "#app"), protection).toEqual([]);
      if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/first-${protection}-${width}-${text}.png` });
      await p.close();
    }
  });
}
