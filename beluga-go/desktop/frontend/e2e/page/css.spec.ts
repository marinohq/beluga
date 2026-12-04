// The browser checks of e2e/css.ts on made-up data: the same ones chat.spec.ts runs between two nodes.
import { expect, test, type Page } from "@playwright/test";
import { focus, following, narrow, reducedMotion } from "../css";
import { allKinds, bob, carol, emit, msg, people, start } from "./people";

async function chat(page: Page, more: object = {}) {
  await start(page, { contacts: people, history: { [bob.short]: allKinds(), [carol.short]: [] }, ...more });
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).not.toHaveCount(0);
}
const theySay = (page: Page) => (text: string) => emit(page, { type: "chat.message", short: bob.short, message: msg({ text, sent_at_ms: Date.now() }) });

test("the log follows", async ({ page }) => {
  await chat(page);
  await following(page, theySay(page));
});

test("a burst of file offers keeps the log at the bottom", async ({ page }) => {
  const many = Array.from({ length: 40 }, (_, i) => msg({ text: `msg ${i} ` + "words ".repeat(6) }));
  for (const spacing of [0, 5, 16]) {
    await start(page, { contacts: people, history: { [bob.short]: many } });
    await page.setViewportSize({ width: 900, height: 600 });
    await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
    await expect(page.locator(".msg")).toHaveCount(40);
    await page.waitForTimeout(250);
    const gap = () => page.locator(".log-scroll").evaluate((e) => Math.round(e.scrollHeight - e.clientHeight - e.scrollTop));
    expect(await gap(), `before burst (${spacing} ms)`).toBeLessThanOrEqual(2);
    await page.evaluate(async ([short, ms]) => {
      const stub = (window as unknown as { stub: { emit: (e: object) => void } }).stub;
      for (let i = 1; i <= 4; i++) {
        stub.emit({ type: "file.offer", transfer: `s9-${ms}-${i}`, short, name: `big${i}.zip`, size: 5e7 });
        if (ms) await new Promise((r) => setTimeout(r, ms));
      }
    }, [bob.short, spacing] as const);
    await expect(page.locator(".transfer")).toHaveCount(4);
    await page.waitForTimeout(300);
    expect(await gap(), `after 4 offers every ${spacing} ms`).toBeLessThanOrEqual(2);
    await theySay(page)(`after ${spacing}`);
    await expect(page.locator(".msg").last()).toContainText(`after ${spacing}`);
    await page.waitForTimeout(250);
    expect(await gap(), `after message (${spacing} ms)`).toBeLessThanOrEqual(2);
    await expect(page.locator(".new-pill")).toHaveCount(0);
  }
});

test("the log follows pictures that load late, and the sender's clock doesn't matter", async ({ page }) => {
  await page.route("**/media/**", async (r) => {
    await new Promise((done) => setTimeout(done, 300));
    // As tall as a picture can be.
    await r.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="300" height="600"/>' });
  });
  await page.setViewportSize({ width: 900, height: 600 });
  await chat(page);
  const short = () => page.locator(".log-scroll").evaluate((e) => Math.round(e.scrollHeight - e.clientHeight - e.scrollTop));
  for (let i = 0; i < 2; i++)
    await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "", file: { name: "a.png", size: 9, mime: "image/png", image: true }, sent_at_ms: Date.now() }) });
  await expect.poll(() => page.locator(".pic img").evaluateAll((es) => es.map((e) => (e as HTMLImageElement).naturalHeight))).toEqual([600, 600]);
  await page.waitForTimeout(250);
  expect(await page.locator(".pic img").first().evaluate((e) => e.clientHeight)).toBeGreaterThan(200);
  expect(await short(), "after the pictures").toBeLessThanOrEqual(2);
  // S4: one message from 2100 stays where it arrived; the next ones come below it, in view, or behind the pill.
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "from 2100", sent_at_ms: Date.UTC(2100, 0) }) });
  await theySay(page)("after it");
  await expect(page.locator(".msg").last()).toContainText("after it");
  await page.waitForTimeout(250);
  expect(await short()).toBeLessThanOrEqual(2);
  await page.locator(".log-scroll").evaluate((e) => (e.scrollTop = 0));
  await page.waitForTimeout(150);
  await theySay(page)("while reading up");
  await expect(page.locator(".new-pill")).toContainText("1 new message");
});

test("reduced motion", async ({ page }) => {
  await chat(page);
  await reducedMotion(page);
});

test("the keyboard", async ({ page }) => {
  await chat(page);
  await focus(page);
});

test("narrow windows and large text", async ({ page }) => {
  await chat(page);
  await narrow(page, async (name) => {
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Rename" }).click();
    await page.getByLabel("Name", { exact: true }).fill(name);
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("heading", { name })).toBeVisible();
  });
});

test("a video plays where it is, and nothing is fetched before the play button", async ({ page }) => {
  const asked: string[] = [];
  await page.route("**/media/**", (r) => {
    asked.push(r.request().url());
    return r.fulfill({ status: 404 });
  });
  await chat(page);
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "", file: { name: "clip.mp4", size: 4_000_000, mime: "video/mp4", video: true }, sent_at_ms: Date.now() }) });
  const v = page.locator("video.vid");
  await expect(v).toHaveAttribute("preload", "none");
  await expect(v).toHaveAttribute("aria-label", /Video clip\.mp4, 3\.8 MiB/);
  expect(await v.evaluate((e) => (e as HTMLVideoElement).autoplay || !(e as HTMLVideoElement).paused)).toBe(false);
  await page.waitForTimeout(300);
  expect(asked).toEqual([]);
  await page.screenshot({ path: "test-results/page/video.png" });
});
