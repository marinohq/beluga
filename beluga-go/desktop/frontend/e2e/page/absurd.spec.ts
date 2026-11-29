// QA MF3: whatever a message says about its time, the conversation is drawn to its end.
import { expect, test } from "@playwright/test";
import { bob, emit, mine, msg, people, start } from "./people";

test("absurd times hide nothing", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  const times = [9e15, 2 ** 63, -9e15, NaN, Infinity, 8.64e15, -8.64e15, -1, null, "soon"] as number[];
  const file = { name: "a.pdf", size: 9, mime: "application/pdf" };
  const history = times.flatMap((t, i) => [msg({ text: `absurd ${i}`, sent_at_ms: t }), mine({ text: `mine ${i}`, sent_at_ms: t }), msg({ text: "", file, sent_at_ms: t }), msg({ text: `after ${i}` })]);
  await start(page, { contacts: people, history: { [bob.short]: history } });
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).toHaveCount(history.length);
  for (let i = 0; i < times.length; i++) {
    await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: `live ${i}`, sent_at_ms: times[i] }) });
    await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: `live after ${i}` }) });
  }
  await expect(page.locator(".msg")).toHaveCount(history.length + 2 * times.length);
  await expect(page.locator(".msg").last()).toContainText("live after 9");
  expect(await page.locator(".log").innerText()).not.toMatch(/Invalid|NaN/);
  expect(errors).toEqual([]);
});
