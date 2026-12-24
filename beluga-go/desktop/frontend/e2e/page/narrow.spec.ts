// A window too narrow for both shows the contacts, with their names, or one conversation with a way back.
import { expect, test, type Page } from "@playwright/test";
import { allKinds, at_, bob, carol, emit, msg, people, start } from "./people";

const list = (p: Page) => p.getByRole("navigation", { name: "Contacts" });
const back = (p: Page) => p.getByRole("button", { name: /^Back to contacts/ });

test("contacts, one conversation, and back", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await start(page, { contacts: people, history: { [bob.short]: allKinds() } });
  for (const { name } of people) {
    const box = await list(page).locator(".cname", { hasText: name }).boundingBox();
    expect(box!.width, `${name} can be read`).toBeGreaterThan(24);
  }
  await list(page).getByRole("button", { name: /Bob/ }).click();
  await expect(list(page)).toBeHidden();
  expect((await page.locator(".conv").boundingBox())!.width).toBeCloseTo(360, 1);
  await page.getByLabel("Message to Bob").fill("half a thought");
  await emit(page, { type: "chat.message", short: carol.short, message: msg({ contact: carol.short }) });
  await expect(back(page)).toHaveAccessibleName("Back to contacts, 1 unread");
  await back(page).press("Enter");
  await expect(page.locator(".conv")).toHaveCount(0);
  expect(await at_(page), "the keyboard is on the contact it came from").toContain("Bob");
  // While the contacts show, no conversation is open: what comes in is unread.
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "news" }) });
  await expect(list(page).getByRole("button", { name: /Bob/ })).toContainText("1 unread");
  await list(page).getByRole("button", { name: /Bob/ }).click();
  await expect(page.getByLabel("Message to Bob"), "the draft is kept").toHaveValue("half a thought");
});

test("a wide window shows both, with no way back to show", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 640 });
  await start(page, { contacts: people });
  await list(page).getByRole("button", { name: /Bob/ }).click();
  await expect(list(page)).toBeVisible();
  await expect(back(page)).toBeHidden();
});

test("an error shows above the contacts too", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await start(page, { contacts: people });
  await emit(page, { type: "node.stopped", error: "it ended" });
  await expect(page.getByRole("alert")).toBeInViewport();
  await expect(list(page).getByRole("button", { name: /Bob/ })).toBeInViewport();
});

test("a name has room beside Verify in a small window with larger text", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await start(page, { contacts: people, settings: { text_size: "larger" } });
  await list(page).getByRole("button", { name: /Carol/ }).click();
  await expect(page.getByRole("button", { name: "Verify", exact: true })).toBeInViewport();
  expect((await page.locator(".conv-head .name-heading").boundingBox())!.width).toBeGreaterThanOrEqual(96);
});
