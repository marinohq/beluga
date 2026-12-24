// The safety number is read aloud group by group.
import { expect, test, type Page } from "@playwright/test";
import { people, start } from "./people";

const list = (p: Page) => p.getByRole("navigation", { name: "Contacts" });

test("a group of the safety number stays in one piece", async ({ page }) => {
  for (const [width, text] of [[320, "100%"], [360, "100%"], [360, "200%"], [1000, "100%"]] as const) {
    await page.setViewportSize({ width, height: 640 });
    await start(page, { contacts: people });
    await list(page).getByRole("button", { name: /Bob/ }).click();
    await page.evaluate((t) => (document.documentElement.style.fontSize = t), text);
    await page.getByRole("button", { name: /Verified/ }).click();
    const groups = page.getByRole("list", { name: "Safety number" }).getByRole("listitem");
    await expect(groups).toHaveCount(12);
    const lines = await groups.evaluateAll((es) => es.map((e) => {
      const r = document.createRange();
      r.selectNodeContents(e);
      return r.getClientRects().length + Number(e.scrollWidth > e.clientWidth + 1);
    }));
    expect(lines, `${width} at ${text}`).toEqual(Array(12).fill(1));
  }
});
