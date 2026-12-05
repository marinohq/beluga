// A friend on another network whose Beluga doesn't answer yet: adding them is not an error, the node keeps trying.
import { expect, test } from "@playwright/test";
import { emit, people, start } from "./people";

test("an invite that can't be redeemed yet waits in the list", async ({ page }) => {
  await start(page, { contacts: people, addWaits: true });
  await page.getByRole("button", { name: "Add contact" }).click();
  await page.getByLabel("Invite link from your friend").fill("beluga://invite/x");
  await page.getByLabel(/Name for them/).fill("Zoe");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("keeps trying until the invite expires");
  await expect(dialog.getByRole("alert")).toHaveCount(0); // not shown as an error
  await dialog.getByRole("button", { name: "OK" }).click();
  await expect(dialog).toHaveCount(0);

  const list = page.getByRole("navigation", { name: "Contacts" });
  const zoe = { short: "dddd0000dddd0000", name: "Zoe", since_ms: Date.now(), expires_ms: Date.now() + 864e5 };
  await emit(page, { type: "contact.pending", pending: [zoe] });
  await expect(list).toContainText("Zoe · waiting…");
  // Added at last: the waiting row becomes a contact.
  await emit(page, { type: "contact.added", contact: { node_id: "n", short: zoe.short, name: "Zoe", verified: false, online: true } });
  await expect(list).not.toContainText("waiting…");
  await expect(list.getByRole("button", { name: /Zoe/ })).toBeVisible();
});

test("a waiting invite can be stopped, and one that ends says so", async ({ page }) => {
  const now = Date.now();
  await start(page, {
    contacts: people,
    pending: [
      { short: "dddd0000dddd0000", name: "Zoe", since_ms: now, expires_ms: now + 864e5 },
      { short: "eeee0000eeee0000", name: "", since_ms: now, expires_ms: now + 864e5 },
    ],
  });
  const list = page.getByRole("navigation", { name: "Contacts" });
  await expect(list).toContainText("Zoe · waiting…");
  await list.getByRole("button", { name: "Stop trying to add Zoe" }).click();
  await expect(list).not.toContainText("Zoe");
  await emit(page, { type: "contact.add_failed", short: "eeee0000eeee0000", name: "", error: "invite expired" });
  await expect(list).not.toContainText("waiting…");
  await expect(page.getByText("Your friend couldn't be added: invite expired")).toBeVisible();
});
