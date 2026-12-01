// The way back in, on a real Go node (QA round 3): a node whose passphrase the app doesn't have, then the wrong one, then
// the right one. e2e/run.sh lock starts everything; the stub in e2e/page can't tell whether the app and the node agree.
import { expect, test } from "@playwright/test";

test("locked messages open with the passphrase, and only with it", async ({ page }) => {
  await page.goto(process.env.ALICE_URL!);
  const card = page.getByRole("region", { name: "Protection" });
  await expect(card).toContainText("Your messages are locked");
  await expect(page.getByRole("navigation", { name: "Contacts" })).toHaveCount(0);
  await card.getByRole("button", { name: "Try again" }).click();
  await expect(card.getByRole("alert")).toHaveText("Still locked: this computer didn't give Beluga the key.", { timeout: 30_000 });
  await card.getByRole("button", { name: "I have a passphrase" }).click();
  await card.getByLabel("Beluga passphrase").fill("not the passphrase");
  await card.getByRole("button", { name: "Try again" }).click();
  await expect(card.getByRole("alert")).toHaveText("That passphrase doesn't open them.", { timeout: 30_000 });
  await card.getByLabel("Beluga passphrase").fill(process.env.PASS!);
  await card.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("button", { name: "Settings" }).or(page.getByRole("heading", { name: "Welcome to Beluga" }))).toBeVisible({ timeout: 30_000 });
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toContain(process.env.PASS!);
  await expect(page.locator("input[type=password]")).toHaveCount(0);
  // The page comes back unlocked, too.
  await page.reload();
  await expect(card).toHaveCount(0);
});
