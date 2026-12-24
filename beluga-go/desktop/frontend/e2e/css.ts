// What only a real browser can check: layout, scrolling, focus and motion. Called from chat.spec.ts
// with two people who are chatting, and from page/css.spec.ts on made-up data; every check is soft, so one failure doesn't hide the next.
import { expect, type Page } from "@playwright/test";

const soft = expect.soft;
/** Waits until what moves has arrived, however long this computer takes. */
export const still = (p: Page) =>
  p.evaluate(async () => {
    for (const a of document.getAnimations()) if (a.effect?.getComputedTiming().endTime !== Infinity) await a.finished.catch(() => {});
  });

/** A narrow window shows one conversation or the contacts with Settings and Invite: go to the contacts. */
export async function home(p: Page) {
  const back = p.getByRole("button", { name: /^Back to contacts/ });
  if (!(await back.isVisible())) return;
  await back.click();
  await still(p);
}
const log = (p: Page) => p.locator(".log-scroll");
const short = (p: Page) => log(p).evaluate((e) => Math.round(e.scrollHeight - e.clientHeight - e.scrollTop));

export async function say(p: Page, text: string) {
  await p.locator("#draft").fill(text);
  await p.keyboard.press("Enter");
  await p.waitForFunction(() => document.querySelector<HTMLTextAreaElement>("#draft")!.value === "", undefined, { polling: 20 });
}

/** T7: the log keeps following, whatever arrives. [theySay]: the other person writes. */
export async function following(me: Page, theySay: (text: string) => Promise<unknown>) {
  await me.setViewportSize({ width: 900, height: 600 });
  await theySay(Array.from({ length: 8 }, (_, i) => `line ${i}`).join(" ".repeat(90)));
  await expect(log(me)).toContainText("line 7");
  for (let i = 0; i < 4; i++) {
    await theySay(`a long message ${i} ` + "with many words to wrap over several lines of the conversation ".repeat(6));
    await me.waitForTimeout(60 * (i % 3)); // in the middle of the push-up, and after it
  }
  await expect(log(me)).toContainText("a long message 3");
  await me.waitForTimeout(400);
  soft(await short(me), "the log follows tall messages").toBeLessThanOrEqual(2);
  await soft(me.locator(".new-pill")).toHaveCount(0);
  for (let i = 0; i < 30; i++) await theySay(`burst ${i}`);
  await expect(log(me)).toContainText("burst 29");
  await me.waitForTimeout(400);
  soft(await short(me), "the log follows a burst").toBeLessThanOrEqual(2);
  // A smaller window keeps the newest message in view.
  await me.setViewportSize({ width: 900, height: 460 });
  await me.waitForTimeout(200);
  soft(await short(me), "the log follows a smaller window").toBeLessThanOrEqual(2);
  await me.setViewportSize({ width: 900, height: 600 });
  // Reading back: the pill, and where the keyboard goes when it is used.
  await log(me).evaluate((e) => (e.scrollTop = 0));
  await me.waitForTimeout(200);
  await theySay("while you read");
  const pill = me.locator(".new-pill");
  await expect(pill).toContainText("1 new message");
  await pill.press("Enter");
  await expect(pill).toHaveCount(0);
  soft(await me.evaluate(() => document.activeElement !== document.body), "the pill keeps focus").toBe(true);
  soft(await short(me)).toBeLessThanOrEqual(2);
  // The log scrolls by keyboard, in webviews too that don't focus a scrolling box by themselves.
  await soft(log(me)).toHaveAttribute("tabindex", "0");
  await log(me).focus();
  await me.keyboard.press("Home");
  await soft.poll(() => log(me).evaluate((e) => e.scrollTop)).toBe(0);
  await me.keyboard.press("End");
  await soft.poll(() => short(me)).toBeLessThanOrEqual(2);
}

/** T1, T2: reduced motion means no animation and no transition at all, on a long log too. */
export async function reducedMotion(me: Page) {
  // 1000 messages, as many nodes as a long history draws.
  await me.evaluate(() => {
    const ol = document.querySelector(".log")!;
    const one = ol.querySelector(".msg")!;
    for (let i = 0; i < 1000; i++) {
      const c = one.cloneNode(true) as HTMLElement;
      c.classList.remove("arrive");
      c.dataset.filler = "";
      ol.prepend(c);
    }
  });
  const watch = () =>
    me.evaluate(() => {
      const w = window as unknown as { started: string[]; gap: number; stop: () => void };
      w.started = [];
      w.gap = 0;
      const note = (e: Event) => w.started.push(`${e.type} ${(e as TransitionEvent).propertyName ?? ""}`);
      for (const t of ["transitionrun", "animationstart"]) document.addEventListener(t, note, true);
      let last = performance.now();
      let on = true;
      const tick = (t: number) => {
        w.gap = Math.max(w.gap, t - last);
        last = t;
        if (on) requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
      w.stop = () => {
        on = false;
        for (const t of ["transitionrun", "animationstart"]) document.removeEventListener(t, note, true);
      };
    });
  const result = () =>
    me.evaluate(() => {
      const w = window as unknown as { started: string[]; gap: number; stop: () => void };
      w.stop();
      return { started: w.started.length, kinds: [...new Set(w.started)], gap: Math.round(w.gap), running: document.getAnimations().length };
    });
  const tour = async (label: string) => {
    await watch();
    await me.getByRole("button", { name: "Settings" }).click();
    const running = await me.evaluate(() => document.getAnimations().length);
    soft(running, `${label}: nothing runs when a dialog opens, its backdrop included`).toBe(0);
    for (const [mode, list, name] of [["Dark", "Dark theme", "Woodcut"], ["Light", "Light theme", "Lagoon"], ["Dark", "Dark theme", "Nord"]]) {
      await me.getByLabel(mode, { exact: true }).check();
      await me.getByRole("radiogroup", { name: list }).getByLabel(name, { exact: true }).check({ force: true });
      await me.waitForTimeout(120);
    }
    await me.getByRole("tab", { name: "About" }).click();
    await me.keyboard.press("Escape");
    await soft(me.locator("dialog")).toHaveCount(0);
    await me.getByRole("button", { name: "More" }).click();
    await me.keyboard.press("Escape");
    const r = await result();
    soft(r.started, `${label}: ${r.kinds.join(", ")}`).toBe(0);
    soft(r.running, label).toBe(0);
    soft(r.gap, `${label}: the longest frame`).toBeLessThan(250);
  };
  await me.emulateMedia({ reducedMotion: "reduce" });
  await tour("system setting");
  await me.emulateMedia({ reducedMotion: "no-preference" });
  await me.getByRole("button", { name: "Settings" }).click();
  await me.getByLabel("Reduce motion").check();
  await expect(me.locator("html")).toHaveAttribute("data-motion", "reduce");
  await me.keyboard.press("Escape");
  await me.waitForTimeout(250);
  await tour("app setting");
  await me.getByRole("button", { name: "Settings" }).click();
  await me.getByLabel("Reduce motion").uncheck();
  await me.keyboard.press("Escape");
  await me.waitForTimeout(250);
  // With motion on, only opacity and transform move, and the colours of a few large surfaces on a theme change.
  await watch();
  await me.getByRole("button", { name: "Settings" }).click();
  await me.waitForTimeout(250);
  await me.getByRole("radiogroup", { name: "Dark theme" }).getByLabel("Woodcut", { exact: true }).check({ force: true });
  await me.waitForTimeout(250);
  const moved = await me.evaluate(() => {
    const w = window as unknown as { started: string[]; stop: () => void };
    w.stop();
    return w.started;
  });
  const allowed = /^animationstart |^transitionrun (opacity|transform|overlay|display|background-color|border-(top|right|bottom|left)-color)$/;
  soft(moved.filter((m) => !allowed.test(m))).toEqual([]);
  soft(moved.filter((m) => /color/.test(m)).length, "colour transitions don't grow with the log").toBeLessThan(60);
  await me.keyboard.press("Escape");
  await me.evaluate(() => document.querySelectorAll("[data-filler]").forEach((e) => e.remove()));
}

/** T3, T4: long names, narrow windows and large text. */
export async function narrow(me: Page, rename: (name: string) => Promise<void>) {
  const long = "Maximiliana Konstantinopoulou von und zu Überwasser";
  await rename(long);
  const measure = () =>
    me.evaluate(() => {
      const h = document.querySelector(".conv-head .name-heading")!.getBoundingClientRect();
      const l = document.querySelector(".log-scroll")!.getBoundingClientRect();
      const out = [...document.querySelectorAll(".meta, .meta button")].map((e) => e.getBoundingClientRect()).filter((r) => r.width && (r.left < l.left - 1 || r.right > l.right + 1)).length;
      const head = [...document.querySelectorAll(".conv-head button")].every((e) => e.getBoundingClientRect().right <= innerWidth + 1);
      return { name: Math.round(h.width), out, head, sideways: document.documentElement.scrollWidth - innerWidth };
    });
  // A name that long under a message that waits: the worst line there is.
  await me.evaluate((n) => {
    const s = [...document.querySelectorAll(".msg.out .state")].pop();
    if (s) s.textContent = ` · Waiting for ${n} to come online`;
  }, long);
  for (const [w, text] of [[1000, ""], [1000, "200%"], [560, ""], [480, ""], [360, ""], [320, ""]] as const) {
    await me.setViewportSize({ width: w, height: 640 });
    await me.evaluate((t) => (document.documentElement.style.fontSize = t), text);
    await me.waitForTimeout(150);
    await still(me); // the page may just have become one pane, which slides in
    const m = await measure();
    const at = `${w}px ${text}`;
    soft(m.name, `${at}: the name has room`).toBeGreaterThanOrEqual(96);
    soft(m.out, `${at}: the line under a message stays in view`).toBe(0);
    soft(m.head, `${at}: the header's buttons stay in view`).toBe(true);
    soft(m.sideways, `${at}: no sideways scroll`).toBeLessThanOrEqual(0);
  }
  await me.evaluate(() => (document.documentElement.style.fontSize = ""));
  await me.setViewportSize({ width: 360, height: 640 });
  await home(me);
  await me.getByRole("button", { name: "Settings" }).click();
  const cut = await me.evaluate(() => {
    const box = document.querySelector(".tab-list")!.getBoundingClientRect();
    return [...document.querySelectorAll('[role="tab"]')].filter((t) => t.getBoundingClientRect().right > box.right + 1).map((t) => t.textContent);
  });
  soft(cut, "no tab is cut off at 360 px").toEqual([]);
  await me.keyboard.press("Escape");
  await me.setViewportSize({ width: 1000, height: 680 });
  await me.locator(".contact").filter({ hasText: long }).click();
  // Text goes the way it is written.
  soft(await me.locator(".msg .bubble").first().getAttribute("dir")).toBe("auto");
  soft(await me.locator(".conv-head .name-heading").getAttribute("dir")).toBe("auto");
  soft(await me.locator(".contact .cname").first().getAttribute("dir")).toBe("auto");
}

/** T9 and dialogs: the keyboard always has a place, and a dialog opens again at once. */
export async function focus(me: Page) {
  const at = () => me.evaluate(() => (document.activeElement as HTMLElement)?.textContent?.trim() || document.activeElement?.getAttribute("aria-label") || document.activeElement?.tagName);
  await me.getByRole("button", { name: "Settings" }).click();
  await me.keyboard.press("Escape");
  await me.getByRole("button", { name: "Settings" }).click();
  await me.waitForTimeout(250);
  await soft(me.getByRole("dialog", { name: "Settings" }), "a dialog opens again right after Escape").toBeVisible();
  await me.getByRole("button", { name: "Make your own theme" }).click();
  const ed = me.getByRole("dialog", { name: "Make your own theme" });
  await ed.getByLabel("Name", { exact: true }).fill("Focus");
  await ed.getByLabel("Text, colour code", { exact: true }).fill((await ed.getByLabel("Background, colour code", { exact: true }).inputValue()));
  // Leaving with a draft asks first.
  await me.keyboard.press("Escape");
  await soft(ed.getByText("Discard your changes?")).toBeVisible();
  soft(await at()).toBe("Keep editing");
  await me.keyboard.press("Enter");
  await soft(ed).toBeVisible();
  await ed.getByRole("button", { name: "Fix it", exact: true }).first().press("Enter");
  soft(await at(), "after Fix it").not.toBe("BODY");
  const all = ed.getByRole("button", { name: /^Fix (all|it for me)/ });
  if (await all.count()) await all.press("Enter");
  soft(await at(), "after fixing everything").toBe("Save theme");
  await ed.getByRole("button", { name: "Save theme" }).press("Enter");
  await expect(ed).toHaveCount(0);
  soft(await at(), "after saving").toMatch(/Make your own theme|Change Focus/);
  await me.getByRole("button", { name: "Change Focus" }).press("Enter");
  const ch = me.getByRole("dialog", { name: "Change your theme" });
  await ch.getByRole("button", { name: "Delete…" }).press("Enter");
  soft(await at(), "before deleting").toBe("Keep it");
  await ch.getByRole("button", { name: "Delete", exact: true }).press("Enter");
  await expect(ch).toHaveCount(0);
  await soft.poll(at, { message: "after deleting" }).toBe("Make your own theme");
  await me.keyboard.press("Escape");
}
