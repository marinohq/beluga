// Links in messages, in a real browser with the app's CSP.
import { expect, test, type Page } from "@playwright/test";
import { bob, msg, people, start } from "./people";

const list = (p: Page) => p.getByRole("navigation", { name: "Contacts" });

test("a link opens in the browser, never in this window", async ({ page, context }) => {
  await start(page, { contacts: people, history: { [bob.short]: [msg({ text: "look: https://example.org/a?b=c, or https://xn--80ak6aa92e.example/" })] } });
  await list(page).getByRole("button", { name: /Bob/ }).click();
  const at = page.url();
  const asked: string[] = [];
  page.on("request", (r) => asked.push(r.url()));
  const link = page.getByRole("link").first();
  await expect(link).toHaveText("https://example.org/a?b=c");
  await link.click();
  await link.click({ button: "middle" });
  await link.click({ modifiers: ["ControlOrMeta"] });
  await link.press("Enter");
  const opened = () => page.evaluate(() => (window as unknown as { stub: { opened?: string[] } }).stub.opened);
  expect(await opened()).toEqual(Array(3).fill("https://example.org/a?b=c"));
  expect(page.url()).toBe(at);
  expect(context.pages()).toHaveLength(1);
  expect(asked, "nothing is fetched, no preview").toEqual([]);
});
