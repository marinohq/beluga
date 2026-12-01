// What only a node can tell: unread counts that outlive the page, and a conversation longer than one page. Bob sends with
// his CLI while Alice's window has nothing open; e2e/run.sh starts both and makes them contacts.
import { expect, test } from "@playwright/test";
import { execFileSync } from "node:child_process";

const bob = (...args: string[]) => {
  const [cmd, ...pre] = JSON.parse(process.env.BOB_CLI!) as string[];
  return execFileSync(cmd, [...pre, ...args], { encoding: "utf8", timeout: 120_000 });
};
// The first load is 1000. Go: more than that, and an unread count stops there. Python keeps no more than that.
const many = Number(process.env.MANY);
const badge = String(Math.min(many + 2, 1000));

test("unread counts outlive a reload, and every old message can be reached", async ({ page }) => {
  test.setTimeout(240_000);
  bob("send", "Alice", "the very first");
  bob("bench", "chat", "Alice", "--count", String(many));
  bob("send", "Alice", "the very last");
  const total = many + 2;

  const contact = page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ });
  const unread = page.locator(".badge");
  await page.goto(process.env.ALICE_URL!);
  await expect(unread).toHaveText(badge, { timeout: 20_000 });
  await page.reload(); // nothing was opened, so nothing was read
  await expect(unread).toHaveText(badge);

  await contact.click();
  const log = page.getByRole("log");
  await expect(log).toContainText("the very last");
  await expect(unread).toHaveCount(0);
  await page.reload();
  await expect(contact).toBeVisible();
  await page.waitForTimeout(500); // a wrong count would come with the contacts
  await expect(unread).toHaveCount(0);
  bob("send", "Alice", "one more");
  await expect(unread).toHaveText("1");
  await page.reload();
  await expect(unread).toHaveText("1");

  await contact.click();
  await expect(log).toContainText("one more");
  // Up to the beginning, a page at a time, with the keyboard's button or by scrolling alone.
  const first = log.getByText("the very first", { exact: true });
  await expect(async () => {
    await page.locator(".log-scroll").evaluate((e) => (e.scrollTop = 0));
    await expect(first).toBeVisible({ timeout: 300 });
  }).toPass({ timeout: 60_000 });
  await expect(log.locator(".bubble")).toHaveCount(total + 1); // none lost between the pages, none twice
  await expect(page.locator(".older")).toHaveCount(0);
});
