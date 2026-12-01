// A key kept by a system keyring, with a real Secret Service of the test's own (never the user's): the window says that
// the messages are locked while the keyring doesn't answer, and opens them once it does. e2e/run.sh keyring starts it.
import { expect, test } from "@playwright/test";
import { execFileSync } from "node:child_process";

test("locked messages open when the keyring is there again", async ({ page }) => {
  await page.goto(process.env.ALICE_URL!);
  const card = page.getByRole("region", { name: "Protection" });
  await expect(card).toContainText("Your messages are locked");
  await expect(page.locator(".scene img")).toBeVisible();
  const again = card.getByRole("button", { name: "Try again" });
  await again.click();
  await expect(card.getByRole("alert")).toHaveText("Still locked: this computer didn't give Beluga the key.", { timeout: 60_000 });
  execFileSync("sh", ["-c", process.env.UNLOCK_KEYRING!], { stdio: "ignore" });
  await again.click();
  await expect(page.getByRole("heading", { name: "Welcome to Beluga" })).toBeVisible({ timeout: 60_000 });
  await expect(page.locator(".welcome-protect")).toHaveText("Your messages are locked on this computer.");
  await page.reload();
  await expect(card).toHaveCount(0);
});
