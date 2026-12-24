// Narrow windows and large text: every control can be reached, and nothing scrolls sideways (WCAG 1.4.10, 1.4.4).
import { expect, test, type Page } from "@playwright/test";
import { home } from "../css";
import { allKinds, bob, emit, people, start } from "./people";

const sizes = [[560, 400, "200%"], [480, 640, "100%"], [360, 640, "100%"], [360, 640, "200%"], [320, 640, "100%"], [320, 640, "125%"]] as const;
const soft = expect.soft;
test.describe.configure({ timeout: 45_000 });

/** Controls of a box that can't be brought into view, and how far the page goes sideways. */
const lost = (page: Page, box: string) =>
  page.evaluate((sel) => {
    const out: string[] = [];
    for (const root of document.querySelectorAll(sel)) {
      const b = root.getBoundingClientRect();
      const left = Math.max(0, b.left);
      const right = Math.min(innerWidth, b.right);
      for (const e of root.querySelectorAll<HTMLElement>("button, input:not(.sr), textarea, select, a[href], summary")) {
        if (!e.checkVisibility()) continue;
        e.scrollIntoView({ block: "nearest", inline: "nearest" });
        const r = e.getBoundingClientRect();
        if (r.left < left - 1 || r.right > right + 1 || r.top < -1 || r.bottom > innerHeight + 1 || r.width < 8)
          out.push(`${e.getAttribute("aria-label") ?? e.textContent?.trim().slice(0, 30)} ${Math.round(r.left)}..${Math.round(r.right)} ${Math.round(r.top)}..${Math.round(r.bottom)}`);
      }
    }
    // Nothing scrolls sideways but the contacts on top of a very narrow window.
    for (const e of document.querySelectorAll<HTMLElement>("#app *"))
      if (/auto|scroll/.test(getComputedStyle(e).overflowX) && e.scrollWidth > e.clientWidth + 1 && e.clientWidth && !e.matches(".sidebar, textarea"))
        out.push(`${e.className} goes sideways ${e.scrollWidth - e.clientWidth}`);
    const side = document.documentElement.scrollWidth - innerWidth;
    if (side > 0) out.push(`sideways ${side}`);
    return out;
  }, box);

/** Buttons of a dialog whose words are broken over lines although there is room for another row. */
const broken = (page: Page) =>
  page.locator("dialog[open]").last().locator(".dialog-actions").evaluate((box) =>
    [...box.querySelectorAll("button")].filter((b) => {
      const words = document.createRange();
      words.selectNodeContents(b);
      if (new Set([...words.getClientRects()].map((r) => Math.round(r.top))).size < 2) return false;
      b.style.whiteSpace = "nowrap";
      const fits = b.scrollWidth <= box.clientWidth - 4; // in a row of its own
      b.style.whiteSpace = "";
      return fits;
    }).map((b) => b.textContent!.trim()));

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
    soft(await page.locator(".meta").evaluateAll((es) => es.filter((e) => e.scrollWidth > e.clientWidth + 1 && e.clientWidth).map((e) => e.textContent))).toEqual([]);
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

  test(`a name without a space: ${at}`, async ({ page }) => {
    const name = "W".repeat(40);
    await start(page, { contacts: [{ ...bob, name }], history: { [bob.short]: allKinds() } });
    await size(page);
    await page.locator(".contact").click();
    await page.waitForTimeout(250);
    const log = (await page.locator(".log-scroll").boundingBox())!;
    for (const m of await page.locator(".meta").all()) {
      const r = await m.boundingBox();
      if (r) soft(r.x >= log.x - 1 && r.x + r.width <= log.x + log.width + 1, (await m.textContent())!.slice(0, 40)).toBe(true);
    }
    soft(await lost(page, "#app"), "a chat").toEqual([]);
    await home(page);
    soft(await lost(page, "#app"), "the contacts").toEqual([]);
  });

  test(`dialogs: ${at}`, async ({ page }) => {
    await start(page, { contacts: people, history: { [bob.short]: allKinds() }, protect: true, info: { name: "Alice", short: "a", protection: "none", backup_made: false } });
    await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
    await size(page);
    const menu = (item: string) => async () => {
      await page.getByRole("button", { name: "More" }).click();
      await page.getByRole("menuitem", { name: item }).click();
    };
    // In a narrow window the contacts and the conversation take turns.
    const chat = async () => {
      const bobs = page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ });
      if (await bobs.isVisible()) await bobs.click();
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
      await (["Invite", "Add", "Settings"].includes(name) ? home(page) : chat());
      await show();
      await page.waitForTimeout(250);
      soft(await lost(page, "dialog[open]"), name).toEqual([]);
      if (name === "Verify") soft(await broken(page), name).toEqual([]);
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
        const ed = page.getByRole("dialog", { name: "Make your own theme" });
        await ed.getByLabel("Name", { exact: true }).fill("Mine");
        await page.keyboard.press("Escape");
        soft(await lost(page, "dialog[open]:last-of-type"), "the editor asks").toEqual([]);
        soft(await broken(page), "the editor asks").toEqual([]);
        await ed.getByRole("button", { name: "Keep editing" }).click();
        await ed.getByRole("button", { name: "Save theme" }).click();
        await expect(ed).toHaveCount(0);
        await page.getByRole("button", { name: "Change Mine" }).click();
        await page.waitForTimeout(250);
        soft(await lost(page, "dialog[open]:last-of-type"), "changing a theme").toEqual([]);
        soft(await broken(page), "changing a theme").toEqual([]);
        await page.getByRole("button", { name: "Delete…" }).click();
        soft(await lost(page, "dialog[open]:last-of-type"), "deleting a theme").toEqual([]);
        soft(await broken(page), "deleting a theme").toEqual([]);
        await page.getByRole("button", { name: "Delete", exact: true }).click();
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

test("four offers push neither the conversation nor the field out of view", async ({ page }) => {
  for (const [w, h] of [[560, 400], [360, 640], [960, 660]]) {
    await page.setViewportSize({ width: w, height: h });
    await start(page, { contacts: people, history: { [bob.short]: allKinds() }, info: { protection: "passphrase", backup_made: false }, protect: true });
    await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
    await expect(page.locator(".nudge")).toBeVisible();
    for (let i = 0; i < 4; i++) await emit(page, { type: "file.offer", transfer: `t${i}`, short: bob.short, name: "setup.exe", size: 5e7 });
    await expect(page.locator(".transfer")).toHaveCount(4);
    await expect(page.locator(".nudge")).toHaveCount(0); // the offers come first
    await page.waitForTimeout(300);
    const draft = (await page.locator("#draft").boundingBox())!;
    expect(draft.y + draft.height, `${w}x${h}`).toBeLessThanOrEqual(h);
    expect((await page.locator(".log-scroll").boundingBox())!.height, `${w}x${h}`).toBeGreaterThan(60);
    // The last one is still reached.
    await page.locator(".transfer").last().getByRole("button", { name: "Decline" }).click();
    await expect.poll(() => page.evaluate(() => (window as unknown as { stub: { answered?: string[] } }).stub.answered)).toContain("t3 no");
  }
});
