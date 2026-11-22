// G1 + G2 "done when": two people meet, chat, verify and part with no terminal at all, on Go nodes and on Python
// nodes. e2e/run.sh starts two apps (server mode), Alice's and Bob's, and passes their URLs.
import { expect, test, type Page } from "@playwright/test";
import { execFile } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// Bob's node CLI, as JSON argv. Errors show the command only (arguments may be paths or invites).
function bobCLI(...args: string[]): Promise<string> {
  const [cmd, ...pre] = JSON.parse(process.env.BOB_CLI!) as string[];
  return new Promise((resolve, reject) =>
    execFile(cmd, [...pre, ...args], { encoding: "utf8" }, (err, out, stderr) =>
      err ? reject(new Error(`bob ${args[0]} failed: ${stderr.trim().split("\n").pop()}`)) : resolve(out),
    ),
  );
}
const sha = (b: Buffer) => createHash("sha256").update(b).digest("hex");

const contact = (p: Page, name: string) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: new RegExp(name) });

test("invite, add, chat, verify, files and remove in the UI", async ({ browser }) => {
  test.setTimeout(120_000);
  // Alice's context may use the clipboard, so "Copy link" can be checked end to end.
  const alice = await (await browser.newContext({ permissions: ["clipboard-read", "clipboard-write"] })).newPage();
  const bob = await (await browser.newContext()).newPage();
  await alice.goto(process.env.ALICE_URL!);
  await bob.goto(process.env.BOB_URL!);

  // 1. Alice invites: a QR code and a link from the same invite.
  await expect(alice.getByRole("heading", { name: "No contacts yet" })).toBeVisible();
  await alice.getByRole("button", { name: "Invite a friend" }).click();
  const link = alice.getByLabel("Invite link");
  await expect(link).toHaveValue(/^beluga:\/\/invite\//);
  await expect(alice.getByAltText("QR code of the invite link")).toBeVisible();
  const uri = await link.inputValue();
  await alice.getByRole("button", { name: "Copy link" }).click();
  await expect(alice.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await alice.evaluate(() => navigator.clipboard.readText())).toBe(uri);
  await alice.getByRole("button", { name: "Close" }).click();

  // 2. Bob adds it with a name of his choosing; both lists update (Alice's through the contact.added event).
  await bob.getByRole("button", { name: "Add a friend's link" }).click();
  await bob.getByLabel("Invite link from your friend").fill(uri);
  await bob.getByLabel(/Name for them/).fill("Alice");
  await bob.getByRole("button", { name: "Add", exact: true }).click();
  await expect(bob.getByRole("heading", { name: "Alice" })).toBeVisible({ timeout: 20_000 });
  await expect(alice.getByRole("navigation", { name: "Contacts" }).getByRole("button").nth(2)).toBeVisible({ timeout: 20_000 });

  // A link that isn't an invite is refused before it reaches the node.
  await bob.getByRole("button", { name: "Add contact" }).click();
  await bob.getByLabel("Invite link from your friend").fill("https://example.org/not-an-invite");
  await bob.getByRole("button", { name: "Add", exact: true }).click();
  await expect(bob.getByRole("alert")).toContainText("doesn't look like a Beluga invite link");
  await bob.keyboard.press("Escape");

  // 3. Chat both ways; contact text stays text.
  await bob.getByLabel("Message to Alice").fill("hi Alice, it's Bob");
  await bob.keyboard.press("Enter");
  await expect(bob.locator(".msg.out .state")).toContainText("Delivered", { timeout: 20_000 });
  const bobOnAlice = alice.getByRole("navigation", { name: "Contacts" }).getByRole("button").nth(2);
  await expect(bobOnAlice).toContainText("1 unread");
  await bobOnAlice.click();
  await expect(alice.locator(".msg:not(.out) .bubble")).toHaveText("hi Alice, it's Bob");
  await alice.getByRole("textbox", { name: /Message to/ }).fill("hello <b>Bob</b>");
  await alice.keyboard.press("Enter");
  await expect(bob.locator(".msg:not(.out) .bubble")).toHaveText("hello <b>Bob</b>", { timeout: 20_000 });
  await expect(bob.locator(".log b")).toHaveCount(0);

  // 4. Both see the same safety number; Bob marks Alice verified.
  const groups = async (p: Page) => {
    await p.getByRole("button", { name: "Verify" }).click();
    const list = p.getByRole("list", { name: "Safety number" });
    await expect(list.getByRole("listitem")).toHaveCount(12);
    await expect(p.getByAltText("The safety number as a QR code")).toBeVisible();
    return list.getByRole("listitem").allTextContents();
  };
  const onBob = await groups(bob);
  const onAlice = await groups(alice);
  expect(onBob).toEqual(onAlice);
  expect(onBob.join("")).toMatch(/^\d{60}$/);
  await alice.keyboard.press("Escape");
  await bob.getByRole("button", { name: "The numbers match" }).click();
  await expect(bob.getByRole("dialog").getByText("✓ Verified", { exact: true })).toBeVisible();
  await bob.keyboard.press("Escape");
  await expect(contact(bob, "Alice")).toContainText("verified");

  // 5. A 100 MiB file (above the 25 MiB auto-accept, so Alice is asked). G3 "done when": with a progress bar.
  const dir = mkdtempSync(join(tmpdir(), "bgf"));
  const src = join(dir, "holiday.bin");
  const data = randomBytes(100 << 20);
  writeFileSync(src, data);
  const sending = bobCLI("file", "Alice", src);
  const offer = alice.getByRole("list", { name: "Files" }).getByRole("listitem").filter({ hasText: "holiday.bin" });
  await expect(offer).toContainText("wants to send you this file (100 MiB)", { timeout: 20_000 });
  // The transfer can finish within a second on loopback: record that a progress bar appeared at all.
  await alice.evaluate(() => {
    const w = window as unknown as { sawProgress: boolean };
    w.sawProgress = false;
    new MutationObserver(() => {
      if (document.querySelector(".transfer progress")) w.sawProgress = true;
    }).observe(document.body, { childList: true, subtree: true });
  });
  await offer.getByRole("button", { name: "Accept" }).click();
  await sending;
  await expect(offer).toContainText("Received · 100 MiB", { timeout: 60_000 });
  await expect(offer.getByRole("button", { name: "Show in folder" })).toBeVisible();
  expect(await alice.evaluate(() => (window as unknown as { sawProgress: boolean }).sawProgress)).toBe(true);
  expect(sha(readFileSync(join(process.env.ALICE_DATA!, "downloads", "holiday.bin")))).toBe(sha(data));
  const sent = bob.getByRole("list", { name: "Files" }).getByRole("listitem").filter({ hasText: "holiday.bin" });
  await expect(sent).toContainText("Sent · 100 MiB");

  // 6. Bob removes Alice: she disappears with the conversation.
  await bob.getByRole("button", { name: "Remove", exact: true }).click();
  await bob.getByRole("button", { name: "Remove Alice" }).click();
  await expect(contact(bob, "Alice")).toHaveCount(0);
  await expect(bob.getByRole("heading", { name: "No contacts yet" })).toBeVisible();
});
