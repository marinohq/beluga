// Motion (design-system.md): only opacity and transform, nothing that keeps running, nothing under reduced motion, and no
// work that grows with the conversation: counted, in animations and in messages touched. Frame times are printed to read,
// never checked: they measure the computer and what else it does.
import { expect, test, type Page } from "@playwright/test";
import { allKinds, bob, carol, dora, emit, msg, people, start } from "./people";

const history = () => Array.from({ length: 1000 }, (_, i) => msg({ text: `number ${i} ` + "and some words ".repeat(i % 7), outgoing: i % 3 === 0, state: i % 3 ? "received" : "delivered" }));

interface Seen {
  worst: number; // the longest frame, ms
  frames: number;
  late: number; // frames over 34 ms
  moved: string[]; // animated properties
  started: number;
  running: number; // afterwards
  touched: number; // messages whose part of the page changed
}
type W = { seen: () => Seen };

/** Does something and watches the frames and animations until they are over. */
async function during(page: Page, act: () => Promise<unknown>, ms = 450): Promise<Seen> {
  await page.evaluate(() => {
    const gaps: number[] = [];
    const moved = new Set<string>();
    const touched = new Set<Element>();
    const changes = new MutationObserver((list) => {
      for (const r of list) {
        const at = r.target instanceof Element ? r.target : r.target.parentElement;
        for (const e of [at, ...r.addedNodes]) {
          const m = e instanceof Element ? e.closest(".log .msg") : null;
          if (m) touched.add(m);
        }
      }
    });
    changes.observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true });
    let started = 0;
    let on = true;
    let last = 0;
    const known = new WeakSet<Animation>();
    const look = () => {
      for (const a of document.getAnimations()) {
        if (known.has(a)) continue;
        known.add(a);
        started++;
        for (const k of (a.effect as KeyframeEffect).getKeyframes()) for (const p of Object.keys(k)) if (!["offset", "computedOffset", "easing", "composite"].includes(p)) moved.add(p);
      }
    };
    const tick = (t: number) => {
      if (last) gaps.push(t - last);
      last = t;
      look();
      if (on) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
    (window as unknown as W).seen = () => {
      on = false;
      look();
      changes.disconnect();
      return { worst: Math.round(Math.max(0, ...gaps)), frames: gaps.length, late: gaps.filter((g) => g > 34).length, moved: [...moved].sort(), started, running: document.getAnimations().length, touched: touched.size };
    };
  });
  await act();
  await page.waitForTimeout(ms);
  return page.evaluate(() => (window as unknown as W).seen());
}
const contacts = (p: Page) => p.getByRole("navigation", { name: "Contacts" });
const allowed = ["opacity", "transform", "overlay", "display"];
const fades = ["backgroundColor", "borderBottomColor", "borderLeftColor", "borderRightColor", "borderTopColor"];

let n = 0;
const arrive = (p: Page) => emit(p, { type: "chat.message", short: bob.short, message: msg({ text: `new ${++n}`, sent_at_ms: Date.now() }) });
async function say(p: Page) {
  await p.locator("#draft").fill("an answer");
  await p.keyboard.press("Enter");
}
const steps: [string, (p: Page) => Promise<unknown>][] = [
  ["opening 1000 messages", (p) => contacts(p).getByRole("button", { name: /Bob/ }).click()],
  ["a message arrives", arrive],
  ["a message is sent", say],
  ["a message from someone else", (p) => emit(p, { type: "chat.message", short: carol.short, message: msg({ contact: carol.short }) })],
  ["a burst of 30", async (p) => { for (let i = 0; i < 30; i++) await arrive(p); }],
  ["switching chats", async (p) => { for (const who of [/Carol/, /Bob/, /Dora/, /Bob/]) await contacts(p).getByRole("button", { name: who }).click(); }],
  ["one more from someone else", (p) => emit(p, { type: "chat.message", short: dora.short, message: msg({ contact: dora.short }) })],
  ["someone comes online", (p) => emit(p, { type: "contact.presence", short: dora.short, online: true })],
  ["a menu opens", (p) => p.getByRole("button", { name: "More" }).click()],
  ["and closes", (p) => p.keyboard.press("Escape")],
  ["Settings opens", (p) => p.getByRole("button", { name: "Settings" }).click()],
  ["another tab", (p) => p.getByRole("tab", { name: "You" }).click()],
  ["and back", (p) => p.getByRole("tab", { name: "Appearance" }).click()],
  ["a theme change", (p) => p.getByLabel("Dark", { exact: true }).check()],
  ["bubbles", (p) => p.getByLabel("Square").check()],
  ["Settings closes", (p) => p.keyboard.press("Escape")],
  ["an offer", (p) => emit(p, { type: "file.offer", transfer: "t1", short: bob.short, name: "a.zip", size: 5e7 })],
];

for (const [label, rate, reduce] of [["as it is", 1, ""], ["a computer four times slower", 4, ""], ["reduced motion (system)", 1, "system"], ["reduced motion (Settings)", 1, "app"]] as const) {
  test(label, async ({ page }) => {
    if (reduce === "system") await page.emulateMedia({ reducedMotion: "reduce" });
    await start(page, { contacts: people, history: { [bob.short]: history(), [carol.short]: allKinds().map((m) => ({ ...m, contact: carol.short })) }, settings: { reduce_motion: reduce === "app" } });
    await expect(contacts(page)).toBeVisible();
    if (rate > 1) await (await page.context().newCDPSession(page)).send("Emulation.setCPUThrottlingRate", { rate });
    const out: string[] = [];
    const never = ["a message from someone else", "one more from someone else", "someone comes online"]; // the contact list
    const redraws = ["opening 1000 messages", "switching chats"];
    for (const [what, act] of steps) {
      const s = await during(page, () => act(page), rate > 1 ? 700 : 450);
      out.push(`${what}: worst ${s.worst} ms, ${s.late} of ${s.frames} late, ${s.started} started, ${s.touched} messages touched`);
      expect.soft(s.running, `${what}: nothing keeps running`).toBe(0);
      expect.soft(s.moved.filter((m) => !allowed.includes(m) && !(what === "a theme change" && fades.includes(m))), what).toEqual([]);
      if (reduce || never.includes(what)) expect.soft(s.started, `${what}: nothing moves`).toBe(0);
      // The conversation has 1000 messages: a step may cost what it brings, never what is there already.
      if (!redraws.includes(what)) expect.soft(s.touched, `${what}: messages touched`).toBeLessThanOrEqual(what === "a burst of 30" ? 32 : 3);
      expect.soft(s.started, `${what}: animations`).toBeLessThan(80);
    }
    console.log(`${label}\n  ${out.join("\n  ")}`);
  });
}
