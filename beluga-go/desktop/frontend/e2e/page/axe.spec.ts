// Every main screen against axe-core's WCAG 2.2 A/AA rules and its best practices, in both themes, wide and narrow. No
// rule is turned off; a finding is fixed in the page.
import { expect, test, type Page } from "@playwright/test";
import axe from "axe-core";
import { home } from "../css";
import { allKinds, bob, carol, emit, mine, msg, people, start } from "./people";

async function check(page: Page, where: string) {
  await page.waitForTimeout(300); // colours are measured once nothing fades
  if (!(await page.evaluate(() => "axe" in window))) await page.evaluate(axe.source); // past the CSP, as a test may
  const found = await page.evaluate(async () => {
    const r = await (window as unknown as { axe: typeof axe }).axe.run(document);
    return { ran: r.passes.length, bad: r.violations.map((v) => `${v.id}: ${v.help}: ${v.nodes.map((n) => n.html.slice(0, 160)).join(" | ")}`) };
  });
  expect(found.ran, where).toBeGreaterThan(8);
  expect.soft(found.bad, where).toEqual([]);
}
const history = {
  [bob.short]: [...allKinds(), msg({ text: "https://example.org/a", reactions: { theirs: "👍", mine: "❤️" } }), mine({ text: "yes, https://example.org/b", reply_to: "none", edited: true }), msg({ text: "", deleted: true })],
  [carol.short]: [],
};
const contact = (p: Page, name: RegExp) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name });

for (const colorScheme of ["light", "dark"] as const)
  for (const [width, height] of [[1000, 720], [360, 640]]) {
    test.describe(`${colorScheme}, ${width} px`, () => {
      test.use({ colorScheme, viewport: { width, height } });

      test("the conversation and the contacts", async ({ page }) => {
        const now = Date.now();
        await start(page, { contacts: people, history, pending: [{ short: "eeee0000eeee0000", name: "Zoe", since_ms: now, expires_ms: now + 864e5 }] });
        await check(page, "nothing open");
        await contact(page, /Bob/).click();
        await check(page, "a chat");
        await emit(page, { type: "chat.message", short: carol.short, message: msg({ contact: carol.short }) });
        await emit(page, { type: "file.offer", transfer: "t1", short: bob.short, name: "holiday.zip", size: 5e7 });
        await emit(page, { type: "file.failed", transfer: "t3", short: bob.short, direction: "in", name: "lost.zip", size: 5e7 });
        await emit(page, { type: "node.stopped", error: "it ended" });
        await check(page, "offers and a banner");
        await page.locator(".conv-head").getByRole("button", { name: "More" }).click();
        await check(page, "a menu");
        await page.keyboard.press("Escape");
        await home(page);
        await check(page, "the contacts, one unread");
      });

      test("a new conversation, no contacts, first run, locked", async ({ page, context }) => {
        await start(page, { contacts: people });
        await contact(page, /Carol/).click();
        await check(page, "no messages");
        for (const [stub, where] of [
          [{ contacts: [] }, "no contacts"],
          [{ contacts: [], settings: { onboarded: false }, protect: true, info: { name: "Al", short: "a", protection: "none" } }, "welcome"],
          [{ protect: true, info: { name: "", short: "a", protection: "key_missing" } }, "locked"],
        ] as const) {
          const p = await context.newPage();
          await start(p, stub as never);
          await check(p, where);
          if (where === "welcome") {
            await p.getByRole("button", { name: "Continue" }).click();
            await check(p, "welcome 2");
          }
          await p.close();
        }
      });

      test("dialogs and settings", async ({ page }) => {
        await start(page, { contacts: people, history, protect: true, info: { name: "Alice", short: "a", protection: "keyring", backup_made: true } });
        for (const [name, open] of [
          ["Invite", () => page.getByRole("button", { name: "Invite", exact: true }).click()],
          ["Add", () => page.getByRole("button", { name: "Add contact" }).click()],
        ] as const) {
          await open();
          await check(page, name);
          await page.keyboard.press("Escape");
          await expect(page.locator("dialog")).toHaveCount(0);
        }
        await page.getByRole("button", { name: "Settings" }).click();
        await check(page, "Appearance");
        for (const tab of ["You", "Protection", "Nearby", "About"]) {
          await page.getByRole("tab", { name: tab }).click();
          await check(page, tab);
        }
        await page.getByRole("tab", { name: "Appearance" }).click();
        await page.getByRole("button", { name: "Make your own theme" }).click();
        await check(page, "the theme editor");
        await page.keyboard.press("Escape");
        await page.keyboard.press("Escape");
        await expect(page.locator("dialog")).toHaveCount(0);
        await contact(page, /Bob/).click();
        const more = async (item: string) => {
          await page.locator(".conv-head").getByRole("button", { name: "More" }).click();
          await page.getByRole("menuitem", { name: item }).click();
        };
        for (const [name, open] of [["Verify", () => page.getByRole("button", { name: /Verified/ }).click()], ["Rename", () => more("Rename")], ["Remove", () => more("Remove")]] as const) {
          await open();
          await check(page, name);
          await page.keyboard.press("Escape");
          await expect(page.locator("dialog")).toHaveCount(0);
        }
      });
    });
  }
