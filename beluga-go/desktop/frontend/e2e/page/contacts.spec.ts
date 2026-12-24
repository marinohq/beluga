// The contact list says what is new and from whom.
import { expect, test } from "@playwright/test";
import { bob, carol, emit, msg, people, start } from "./people";

test("an unread contact shows the newest message, one line, until it is read", async ({ page }) => {
  await start(page, { contacts: people });
  const list = page.getByRole("navigation", { name: "Contacts" });
  const row = list.getByRole("button", { name: /Carol/ });
  await emit(page, { type: "chat.message", short: carol.short, message: msg({ contact: carol.short, text: "first" }) });
  await emit(page, { type: "chat.message", short: carol.short, message: msg({ contact: carol.short, text: "are you\nthere? " + "word ".repeat(60) }) });
  await expect(row).toContainText("2 unread");
  const news = row.locator(".c-news");
  await expect(news).toContainText("are you there? word");
  const [r, n] = [(await row.boundingBox())!, (await news.boundingBox())!];
  expect(n.x + n.width).toBeLessThanOrEqual(r.x + r.width);
  const other = (await list.getByRole("button", { name: /Bob/ }).boundingBox())!;
  expect(Math.abs(r.height - other.height), "the row doesn't grow").toBeLessThanOrEqual(2);
  await row.click();
  await expect(news).toHaveCount(0);
  await expect(list.getByRole("button", { name: /Bob/ }).locator(".c-news")).toHaveCount(0);
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "", file: { name: "plan.pdf", size: 9, mime: "application/pdf" } }) });
  await expect(list.getByRole("button", { name: /Bob/ })).toContainText("plan.pdf");
});
