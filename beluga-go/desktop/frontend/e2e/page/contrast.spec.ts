// Every built-in theme, where text is really drawn: plain and over a wallpaper, at rest and under the pointer.
import { expect, test, type Page } from "@playwright/test";
import { allKinds, bob, carol, dora, emit, msg, people, start } from "./people";
import { unreadable } from "./pixels";

type Look = { looks: () => { themes: string[]; wallpapers: string[] }; look: (t: string, w?: string) => void };

/** Measures what is on screen now in every theme. [walls]: which wallpapers too. */
async function inEveryTheme(page: Page, where: string, walls: "none" | "one" | "all" = "none") {
  const blank = await page.context().newPage();
  const { themes, wallpapers } = await page.evaluate(() => (window as unknown as { stub: Look }).stub.looks());
  expect(themes.length).toBeGreaterThanOrEqual(31);
  const kinds = walls === "none" ? ["none"] : walls === "one" ? ["none", "carved"] : ["none", ...wallpapers];
  const bad = new Map<string, string[]>();
  let runs = 0;
  for (const wall of kinds) {
    for (const theme of themes) {
      await page.evaluate(([t, w]) => (window as unknown as { stub: Look }).stub.look(t, w), [theme, wall]);
      for (const hovered of wall === "none" ? [false, true] : [false]) {
        const r = await unreadable(page, blank, hovered);
        runs += r.runs;
        for (const f of r.failures) {
          const k = f.what + (hovered ? " (hovered)" : "");
          bad.set(k, [...(bad.get(k) ?? []), `${theme}/${wall} ${f.got}<${f.need} ${f.fg} on ${f.bg}`]);
        }
      }
    }
  }
  await blank.close();
  expect(runs).toBeGreaterThan(themes.length * 2);
  console.log(`${where}: ${runs} text runs`);
  expect.soft([...bad].map(([k, v]) => `${k}: ${v.length}× e.g. ${v.slice(0, 3).join("; ")}`), where).toEqual([]);
}
const contacts = (p: Page) => p.getByRole("navigation", { name: "Contacts" });

async function chat(page: Page, more: object = {}) {
  await start(page, { contacts: people, history: { [bob.short]: allKinds(), [dora.short]: [] }, ...more });
  await contacts(page).getByRole("button", { name: /Bob/ }).click();
  await expect(page.getByRole("log")).toContainText("sent.pdf");
}

test("the conversation", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 1000 });
  await chat(page, { older: { [bob.short]: [msg()] }, slow: 1e9 });
  await expect(page.locator(".older")).toBeVisible();
  await emit(page, { type: "chat.message", short: carol.short, message: msg({ contact: carol.short }) });
  await emit(page, { type: "file.offer", transfer: "t1", short: bob.short, name: "holiday.zip", size: 5e7 });
  await emit(page, { type: "file.offer", transfer: "t4", short: bob.short, name: "setup.exe", size: 5e7 });
  await emit(page, { type: "file.started", transfer: "t2", short: bob.short, direction: "in", name: "film.mkv", size: 5e7 });
  await emit(page, { type: "file.failed", transfer: "t3", short: bob.short, direction: "in", name: "lost.zip", size: 5e7 });
  await page.getByLabel("Message to Bob").fill("a draft");
  await inEveryTheme(page, "conversation", "all");
});

test("menu, pill, banner, drop hint", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 420 });
  await chat(page, { older: { [bob.short]: [msg()] }, slow: 1e9 });
  await page.locator(".log-scroll").evaluate((e) => (e.scrollTop = 0));
  await page.waitForTimeout(150);
  await emit(page, { type: "chat.message", short: bob.short, message: msg() });
  await expect(page.locator(".new-pill")).toBeVisible();
  await expect(page.locator(".older")).toBeInViewport();
  await emit(page, { type: "node.stopped", error: "it ended" });
  await page.getByRole("button", { name: "More" }).click();
  await inEveryTheme(page, "menu", "one");
  await page.keyboard.press("Escape");
  await page.locator(".conv").evaluate((e) => e.classList.add("file-drop-target-active"));
  // It lies over the conversation on purpose, and lets the pointer through: only its own words count.
  await page.locator(".drop-hint").evaluate((e) => ((e as HTMLElement).style.pointerEvents = "auto"));
  await inEveryTheme(page, "drop hint", "one");
});

test("no messages yet, no contacts, nothing open, welcome", async ({ page, context }) => {
  await chat(page);
  await contacts(page).getByRole("button", { name: /Dora/ }).click();
  await inEveryTheme(page, "no messages", "one");
  for (const [stub, where] of [
    [{ contacts: people }, "nothing open"],
    [{ contacts: [] }, "no contacts"],
    [{ contacts: [], settings: { onboarded: false } }, "welcome"],
  ] as const) {
    const p = await context.newPage();
    await start(p, stub as never);
    await inEveryTheme(p, where);
    if (where === "welcome") {
      await p.getByRole("button", { name: "Continue" }).click();
      await inEveryTheme(p, "welcome 2");
    }
    await p.close();
  }
});

test("settings", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 760 });
  await chat(page);
  await page.getByRole("button", { name: "Settings" }).click();
  await page.waitForTimeout(250);
  await inEveryTheme(page, "appearance", "one");
  await page.locator(".theme-fold").nth(0).locator("summary").click();
  await page.locator(".look-choices").evaluate((e) => (e.scrollTop = e.scrollHeight));
  await inEveryTheme(page, "appearance, further down");
  for (const tab of ["You", "Nearby", "About"]) {
    await page.getByRole("tab", { name: tab }).click();
    await inEveryTheme(page, tab);
  }
});

test("the theme editor", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 1000 });
  await chat(page);
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("button", { name: "Make your own theme" }).click();
  const ed = page.getByRole("dialog", { name: "Make your own theme" });
  await ed.getByLabel("Text, colour code", { exact: true }).fill("#777777");
  await ed.getByText("All colours").click();
  await page.waitForTimeout(250);
  // The preview box shows the draft, which may well be unreadable; everything around it must not be.
  await page.locator(".editor-preview").evaluate((e) => ((e as HTMLElement).hidden = true));
  await inEveryTheme(page, "editor");
  await ed.locator(".dialog-body").evaluate((e) => (e.scrollTop = e.scrollHeight));
  await inEveryTheme(page, "editor, further down");
  await page.keyboard.press("Escape");
  await expect(ed.getByText("Discard your changes?")).toBeVisible();
  await ed.locator(".dialog-body").evaluate((e) => (e.scrollTop = e.scrollHeight));
  await inEveryTheme(page, "editor, discard");
});

test("the other dialogs", async ({ page }) => {
  await chat(page);
  const open: [string, () => Promise<void>][] = [
    ["Invite", () => page.getByRole("button", { name: "Invite", exact: true }).click()],
    ["Add", () => page.getByRole("button", { name: "Add contact" }).click()],
    ["Verify", () => page.getByRole("button", { name: /Verified/ }).first().click()],
    ["Rename", () => page.getByRole("button", { name: "More" }).click().then(() => page.getByRole("menuitem", { name: "Rename" }).click())],
    ["Remove", () => page.getByRole("button", { name: "More" }).click().then(() => page.getByRole("menuitem", { name: "Remove" }).click())],
  ];
  for (const [name, show] of open) {
    await show();
    await page.waitForTimeout(250);
    await inEveryTheme(page, name);
    await page.keyboard.press("Escape");
    await expect(page.locator("dialog")).toHaveCount(0);
  }
});

test("protection, the reminder and the one-time code", async ({ page, context }) => {
  type P = { stub: { answerUnlock: (r: object) => void; answerProtect: (r: object) => void; answerRecovery: (r: object) => void } };
  const info = (protection: string) => ({ name: "Alice", short: "a", protection, backup_made: false });
  const open = async (p: Page, protection: string, more: object = {}) => {
    await chat(p, { protect: true, info: info(protection), ...more });
    await p.getByRole("button", { name: "Settings" }).click();
    await p.getByRole("tab", { name: "Protection" }).click();
    await p.waitForTimeout(250);
  };
  await open(page, "none");
  await inEveryTheme(page, "not protected");
  await page.getByRole("button", { name: "Protect this computer" }).click();
  await inEveryTheme(page, "confirm");
  await page.getByRole("button", { name: "Protect now" }).click();
  await inEveryTheme(page, "working");
  await page.evaluate(() => (window as unknown as P).stub.answerProtect({ ok: false, needsPassphrase: true }));
  await page.getByLabel("Passphrase").fill("three calm whales");
  await page.getByLabel("Again").fill("three calm");
  await inEveryTheme(page, "passphrase");
  await page.getByLabel("Again").fill("three calm whales");
  await page.getByRole("button", { name: "Protect now" }).click();
  await page.evaluate(() => (window as unknown as P).stub.answerProtect({ ok: false, message: "The disk is full.", unchanged: true }));
  await inEveryTheme(page, "failed");
  const l = await context.newPage();
  await start(l, { contacts: people, protect: true, info: info("key_missing") } as never);
  await l.getByRole("button", { name: "Try again" }).click();
  await l.evaluate(() => (window as unknown as P).stub.answerUnlock({ ok: false, locked: true }));
  await l.getByRole("button", { name: "I have a passphrase" }).click();
  await l.getByRole("button", { name: "How to get back in" }).click();
  await inEveryTheme(l, "locked");
  await l.close();
  const p = await context.newPage();
  await chat(p, { protect: true, info: info("keyring") });
  await inEveryTheme(p, "nudge");
  await p.close();
  const q = await context.newPage();
  await open(q, "keyring", { settings: { recovery_pending: true } });
  await inEveryTheme(q, "protected");
  await q.getByRole("button", { name: "Save a recovery file" }).click();
  await q.evaluate(() => (window as unknown as P).stub.answerRecovery({ code: "K7QD-2MXP-9WTR-FH4C" }));
  await q.keyboard.press("Escape");
  await q.waitForTimeout(250);
  await inEveryTheme(q, "code");
});
