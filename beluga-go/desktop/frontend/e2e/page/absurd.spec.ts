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
  // No day of its own for a time that is none: no empty box between the messages, and never twice the same day in a row.
  const days = await page.locator(".day").allInnerTexts();
  expect(days.length).toBeGreaterThan(0);
  expect(days.filter((d) => !d.trim())).toEqual([]);
  expect(days.filter((d, i) => i && d === days[i - 1])).toEqual([]);
  expect(errors).toEqual([]);
});

test("an invite without a time it ends", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await start(page, { contacts: people, inviteUntil: 9e15 });
  await page.getByRole("button", { name: "Invite", exact: true }).click();
  const d = page.getByRole("dialog", { name: "Invite a friend" });
  await expect(d.getByRole("button", { name: /Copy/ })).toBeVisible();
  expect(await d.innerText()).not.toMatch(/Invalid|NaN|until\s*[.,]|until\s*$/m);
  expect(errors).toEqual([]);
});
