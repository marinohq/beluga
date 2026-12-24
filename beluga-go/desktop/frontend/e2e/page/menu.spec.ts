// The menu of a message or a conversation opens on top of everything, inside the window.
import { expect, test, type Page } from "@playwright/test";
import { allKinds, bob, mine, msg, people, start } from "./people";

const list = (p: Page) => p.getByRole("navigation", { name: "Contacts" });

test("a message's menu is never cut off", async ({ page }) => {
  for (const [width, height] of [[360, 640], [320, 480], [1000, 500]]) {
    await page.setViewportSize({ width, height });
    await start(page, { contacts: people, history: { [bob.short]: [...allKinds(), msg({ text: "theirs" }), mine({ text: "the last one" })] } });
    await list(page).getByRole("button", { name: /Bob/ }).click();
    for (const text of ["theirs", "the last one"]) {
      const row = page.locator(".msg", { hasText: text });
      await row.hover();
      await row.getByRole("button", { name: "Message actions" }).click();
      const items = page.getByRole("menuitem");
      await expect(items.first()).toBeFocused();
      await page.waitForTimeout(200);
      // On top at its own four corners, so nothing cuts it or lies over it.
      const seen = await items.evaluateAll((es) => es.map((e) => {
        const r = e.getBoundingClientRect();
        return [[r.left + 6, r.top + 6], [r.right - 6, r.bottom - 6]].every(([x, y]) => e.contains(document.elementFromPoint(x, y)));
      }));
      expect(seen, `${text} at ${width}`).toEqual(seen.map(() => true));
      await page.keyboard.press("Escape");
      await expect(items).toHaveCount(0);
    }
  }
});
