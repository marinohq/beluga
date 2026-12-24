// G1 + G2 "done when": two people meet, chat, verify and part with no terminal at all, on Go nodes and on Python
// nodes. G4: a fresh install starts at the welcome screens and reaches "message sent" from there. e2e/run.sh starts two apps (server mode), Alice's and Bob's, and passes their URLs.
import { expect, test, type Page } from "@playwright/test";
import { execFile } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { focus, following, narrow, reducedMotion, say } from "./css";

// Bob's node CLI, as JSON argv. Errors show the command only (arguments may be paths or invites).
function bobCLI(...args: string[]): Promise<string> {
  const [cmd, ...pre] = JSON.parse(process.env.BOB_CLI!) as string[];
  return new Promise((resolve, reject) =>
    execFile(cmd, [...pre, ...args], { encoding: "utf8" }, (err, out, stderr) =>
      err ? reject(new Error(`bob ${args[0]} failed: ${stderr.trim().split("\n").pop()}`)) : resolve(out),
    ),
  );
}
// 100 MiB each: gone after the test, passed or failed (/tmp is memory on many systems).
const temp: string[] = [];
const tempDir = () => (temp.push(mkdtempSync(join(tmpdir(), "bgf"))), temp[temp.length - 1]);
test.afterEach(() => temp.splice(0).forEach((d) => rmSync(d, { recursive: true, force: true })));
const sha = (b: Buffer) => createHash("sha256").update(b).digest("hex");
// A 1×1 PNG: enough for the webview to decode it.
const PNG_1PX = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

const contact = (p: Page, name: string) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: new RegExp(name) });

test("invite, add, chat, verify, files and remove in the UI", async ({ browser }) => {
  test.setTimeout(180_000);
  // Alice's context may use the clipboard, so "Copy link" can be checked end to end.
  const alice = await (await browser.newContext({ permissions: ["clipboard-read", "clipboard-write"] })).newPage();
  const bob = await (await browser.newContext()).newPage();
  await alice.goto(process.env.ALICE_URL!);
  await bob.goto(process.env.BOB_URL!);

  // 0. Fresh installs start at the welcome screens: a name, then a first friend.
  for (const [p, name] of [[alice, "Alice"], [bob, "Bob"]] as const) {
    await expect(p.getByRole("heading", { name: "Welcome to Beluga" })).toBeVisible();
    await expect(p.getByLabel("What should your friends call you?")).toBeFocused();
    await p.getByLabel("What should your friends call you?").fill(name);
    await p.getByRole("button", { name: "Continue" }).click();
    await expect(p.getByRole("heading", { name: "Add your first friend" })).toBeVisible();
  }

  // 1. Alice invites from the welcome screen: a QR code and a link from the same invite.
  await alice.getByRole("button", { name: "Invite a friend" }).click();
  const link = alice.getByLabel("Invite link");
  await expect(link).toHaveValue(/^beluga:\/\/invite\//);
  await expect(alice.getByAltText("QR code of the invite link")).toBeVisible();
  const uri = await link.inputValue();
  await alice.getByRole("button", { name: "Copy link" }).click();
  await expect(alice.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await alice.evaluate(() => navigator.clipboard.readText())).toBe(uri);
  // The same invite as a web address, for a friend without Beluga; Bob's app takes that form too.
  await alice.getByRole("button", { name: "Copy as a web address" }).click();
  await expect(link).toHaveValue(/^https:/);
  await expect(alice.getByRole("button", { name: "Copied" })).toBeVisible();
  const web = await alice.evaluate(() => navigator.clipboard.readText());
  expect(web).toBe(await link.inputValue());
  expect(web.split("#")[1]).toBe(uri.split("/").pop());
  await alice.getByRole("button", { name: "Close" }).click();
  await expect(alice.getByRole("heading", { name: "No contacts yet" })).toBeVisible();

  // 2. Bob adds it with a name of his choosing; both lists update (Alice's through the contact.added event).
  await bob.getByRole("button", { name: "I have a link" }).click();
  await bob.getByLabel("Invite link from your friend").fill(web);
  await bob.getByLabel(/Name for them/).fill("Alice");
  await bob.getByRole("button", { name: "Add", exact: true }).click();
  await expect(bob.getByRole("heading", { name: "Alice" })).toBeVisible({ timeout: 20_000 });
  await expect(alice.locator(".contact").first()).toBeVisible({ timeout: 20_000 });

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
  const bobOnAlice = alice.locator(".contact").first();
  await expect(bobOnAlice).toContainText("1 unread");
  await bobOnAlice.click();
  await expect(alice.locator(".msg:not(.out) .bubble")).toHaveText("hi Alice, it's Bob");
  await alice.getByRole("textbox", { name: /Message to/ }).fill("hello <b>Bob</b>");
  await alice.keyboard.press("Enter");
  await expect(bob.locator(".msg:not(.out) .bubble")).toHaveText("hello <b>Bob</b>", { timeout: 20_000 });
  await expect(bob.locator(".log b")).toHaveCount(0);

  // 3b. Alice gives Bob a name only she sees; Bob's side doesn't change.
  await expect(alice.getByRole("heading", { name: "Bob" })).toBeVisible();
  await alice.getByRole("button", { name: "More" }).click();
  await alice.getByRole("menuitem", { name: "Rename" }).click();
  await alice.getByLabel("Name", { exact: true }).fill("Bobby");
  await alice.getByRole("dialog").getByRole("button", { name: "Save" }).click();
  await expect(alice.getByRole("heading", { name: "Bobby" })).toBeVisible();
  await expect(contact(alice, "Bobby")).toHaveCount(1);
  await expect(bob.getByRole("heading", { name: "Alice" })).toBeVisible();

  // 3c. Settings: appearance applies at once and survives a reload; the Nearby switch answers either way.
  await alice.getByRole("button", { name: "Settings" }).click();
  expect(await alice.evaluate(() => !!document.activeElement?.closest("dialog"))).toBe(true);
  await alice.getByRole("tab", { name: "You" }).click();
  await expect(alice.getByLabel("Your name")).toHaveValue("Alice");
  await alice.keyboard.press("ArrowUp"); // back to Appearance, with the keyboard
  await expect(alice.getByRole("tab", { name: "Appearance" })).toBeFocused();
  await alice.getByLabel("Dark", { exact: true }).check();
  await alice.getByRole("radiogroup", { name: "Dark theme" }).getByLabel("Nord").check({ force: true });
  const bg = () => alice.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--bg"));
  await expect.poll(bg).toBe("#2e3440");
  await alice.getByLabel("Larger").check();
  await expect(alice.locator("html")).toHaveAttribute("data-theme", "dark");
  await expect(alice.locator("html")).toHaveAttribute("data-text", "larger");
  // A theme of one's own: refused while it can't be read, fixed in one click, saved, and still there after a reload.
  await alice.getByRole("button", { name: "Make your own theme" }).click();
  const editor = alice.getByRole("dialog", { name: "Make your own theme" });
  await editor.getByLabel("Name", { exact: true }).fill("Alice's sea");
  await editor.getByLabel("Background, colour code", { exact: true }).fill("#102030");
  await editor.getByLabel("Text, colour code", { exact: true }).fill("#203040");
  await expect(editor.getByRole("button", { name: "Save theme" })).toBeDisabled();
  await editor.getByRole("button", { name: /^Fix (all|it for me)/ }).click();
  await expect(editor.getByText("Everything is easy to read.")).toBeVisible();
  await editor.getByRole("button", { name: "Save theme" }).click();
  await expect(editor).toHaveCount(0);
  await expect.poll(bg).toBe("#102030");
  await alice.getByRole("tab", { name: "Nearby" }).click();
  const near = alice.getByRole("switch");
  await expect(near).toHaveAttribute("aria-checked", "false");
  if (await near.isEnabled()) {
    // CI machines have no Bluetooth adapter: then the switch stays off and says why.
    await near.click();
    await expect(alice.getByRole("dialog").getByRole("alert").or(alice.getByRole("switch", { checked: true }))).toBeVisible();
    if ((await near.getAttribute("aria-checked")) === "true") await near.click();
  }
  await alice.keyboard.press("Escape");
  await alice.reload();
  await expect(alice.locator("html")).toHaveAttribute("data-theme", "dark");
  await expect.poll(bg).toBe("#102030");
  // Deleting it while it is in use falls back to Beluga's.
  await alice.getByRole("button", { name: "Settings" }).click();
  await alice.getByRole("button", { name: "Change Alice's sea" }).click();
  await alice.getByRole("button", { name: "Delete…" }).click();
  await alice.getByRole("button", { name: "Delete", exact: true }).click();
  await expect.poll(bg).toBe("#141b27");
  await alice.keyboard.press("Escape");
  await expect(alice.getByRole("heading", { name: "Welcome to Beluga" })).toHaveCount(0);
  await contact(alice, "Bobby").click();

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
  const dir = tempDir();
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
  await alice.waitForTimeout(550); // S8: Accept ignores accidental clicks during the first 500 ms
  await offer.getByRole("button", { name: "Accept" }).click();
  await sending;
  // Once it arrived, the file is an item of the conversation (local-api.md "file item"), not a transfer row.
  const got = alice.getByRole("log").getByRole("listitem").filter({ hasText: "holiday.bin" });
  await expect(got).toContainText("100 MiB", { timeout: 60_000 });
  await expect(got.getByRole("button", { name: "Show in folder" })).toBeVisible();
  await expect(offer).toHaveCount(0);
  expect(await alice.evaluate(() => (window as unknown as { sawProgress: boolean }).sawProgress)).toBe(true);
  expect(sha(readFileSync(join(process.env.ALICE_DATA!, "downloads", "holiday.bin")))).toBe(sha(data));
  const sent = bob.getByRole("log").getByRole("listitem").filter({ hasText: "holiday.bin" });
  await expect(sent).toContainText("Sent");

  // 5b. A picture shows inline, from the app's checked media route, and opens full-window.
  const pic = join(dir, "dot.png");
  writeFileSync(pic, Buffer.from(PNG_1PX, "base64"));
  await bobCLI("file", "Alice", pic);
  const picture = alice.getByRole("button", { name: /^Picture dot\.png/ });
  await expect(picture).toBeVisible({ timeout: 20_000 });
  await expect.poll(() => picture.locator("img").evaluate((i) => (i as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  await picture.click();
  await expect(alice.getByRole("dialog", { name: "Picture: dot.png" })).toBeVisible();
  await alice.keyboard.press("Escape");
  await expect(alice.getByRole("dialog", { name: "Picture: dot.png" })).toHaveCount(0);

  // 5c. What only a browser shows: following the log, reduced motion, narrow windows, the keyboard.
  await following(alice, (text) => say(bob, text));
  await reducedMotion(alice);
  await focus(alice);
  await narrow(alice, async (name) => {
    await alice.getByRole("button", { name: "More" }).click();
    await alice.getByRole("menuitem", { name: "Rename" }).click();
    await alice.getByLabel("Name", { exact: true }).fill(name);
    await alice.getByRole("dialog").getByRole("button", { name: "Save" }).click();
    await expect(alice.getByRole("heading", { name })).toBeVisible();
  });

  // 6. Bob removes Alice: she disappears with the conversation.
  await bob.getByRole("button", { name: "More" }).click();
  await bob.getByRole("menuitem", { name: "Remove" }).click();
  await bob.getByRole("button", { name: "Remove Alice" }).click();
  await expect(contact(bob, "Alice")).toHaveCount(0);
  await expect(bob.getByRole("heading", { name: "No contacts yet" })).toBeVisible();
});
