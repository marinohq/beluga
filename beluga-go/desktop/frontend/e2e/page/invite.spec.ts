import { expect, test } from "@playwright/test";
import { people, start } from "./people";

// The normal link comes first; the web address, which involves a website, only when the user asks for it.
// What lands on the clipboard: e2e/chat.spec.ts.
test("an invite can be copied as a link or as a web address", async ({ page }) => {
  await page.setViewportSize({ width: 560, height: 520 });
  await start(page, { contacts: people });
  await page.getByRole("button", { name: "Invite", exact: true }).click();
  const box = page.getByLabel("Invite link", { exact: true });
  await expect(box).toHaveValue(/^beluga:\/\/invite\//);

  await page.getByRole("button", { name: "Copy as a web address" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toHaveCount(1);
  await expect(box).toHaveValue(/^https:\/\/marinohq\.github\.io\/beluga\/invite\/#/);

  await page.getByRole("button", { name: "Copy link" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toHaveCount(1);
  await expect(box).toHaveValue(/^beluga:/);
});
