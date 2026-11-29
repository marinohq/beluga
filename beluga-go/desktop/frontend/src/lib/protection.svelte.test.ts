import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import BackupNudge from "./BackupNudge.svelte";
import ProtectionCard from "./ProtectionCard.svelte";
import ProtectionNotice from "./ProtectionNotice.svelte";
import RecoveryCode from "./RecoveryCode.svelte";
import { cardText, firstRunLine, readProtection, showBackupNudge, showCodeReminder, words, type Protection, type ProtectionActions, type ProtectResult, type ProtectionState, type UnlockResult } from "./protection";
import { ProtectionFlow } from "./protection-flow.svelte";

const copySecret = vi.hoisted(() => vi.fn(async (_: string) => true));
vi.mock("./node", () => ({ copySecret }));
beforeAll(() => {
  // jsdom has no modal dialogs
  HTMLDialogElement.prototype.showModal ??= function () { this.open = true; };
  HTMLDialogElement.prototype.close ??= function () { this.open = false; this.dispatchEvent(new Event("close")); };
});

const p = (state: ProtectionState, backupMade: boolean | null = false): Protection => ({ state, backupMade });

describe("protection", () => {
  it("believes only states the node reports and the page knows", () => {
    expect(readProtection({ protection: "keyring", backup_made: true })).toEqual(p("keyring", true));
    expect(readProtection({ protection: "none" })).toEqual(p("none", null));
    for (const bad of [undefined, null, {}, { protection: "" }, { protection: "super" }, { protection: true }]) expect(readProtection(bad)).toBeNull();
  });

  it("uses plain words and one action per state", () => {
    const texts = (["keyring", "passphrase", "none", "key_missing"] as const).map((s) => cardText(p(s)));
    expect(texts.map((t) => t.action)).toEqual(["recovery", "recovery", "protect", "back-in"]);
    for (const t of texts) expect(`${t.title} ${t.body} ${t.label}`).not.toMatch(/keyring|KDF|identity|encrypt|cipher|database/i);
    expect(cardText(p("none")).label).toBe("Protect this computer");
    expect(cardText(p("keyring", true)).label).toBe("Save a new recovery file");
  });

  it("claims no more than the node does", () => {
    const all = [...(["keyring", "passphrase", "none", "key_missing"] as const).map((s) => cardText(p(s)).body), ...Object.values(words), firstRunLine(p("keyring")), firstRunLine(p("none"))];
    for (const t of all) {
      // Files sent and received are not locked, and nothing can promise that a copied disk is useless.
      expect(t).not.toMatch(/can't be read|cannot be read|nobody can read|everything|all your (data|files)|when you log in|safe/i);
    }
    for (const t of [cardText(p("keyring")).body, cardText(p("passphrase")).body, words.confirm, words.done]) expect(t).toMatch(/files you send or receive are not/);
    for (const t of [words.restore, words.nudge]) expect(t).toMatch(/up to when you saved it/);
    expect(words.codeHolds).toMatch(/as they were when you saved the file.*files you sent or received, is not in it/);
    expect(words.copied).toMatch(/Other apps/);
  });

  it("says on first run what the node reports", () => {
    expect(firstRunLine(p("keyring"))).toBe("Your messages are locked on this computer.");
    expect(firstRunLine(p("none"))).toBe("Anyone who can copy this computer's files can read your messages.");
    for (const x of [p("key_missing"), null]) expect(firstRunLine(x)).toBe("");
  });

  it("reminds once, after the first contact, and only when it can help", () => {
    const can: ProtectionActions = { saveRecovery: async () => null };
    expect(showBackupNudge(p("keyring"), 1, false, can)).toBe(true);
    expect(showBackupNudge(p("passphrase"), 1, false, can)).toBe(true);
    expect(showBackupNudge(p("keyring"), 0, false, can)).toBe(false);
    expect(showBackupNudge(p("keyring"), 1, true, can)).toBe(false);
    expect(showBackupNudge(p("keyring", true), 1, false, can)).toBe(false);
    expect(showBackupNudge(p("keyring", null), 1, false, can)).toBe(false);
    expect(showBackupNudge(p("keyring"), 1, false, {})).toBe(false);
    expect(showBackupNudge(null, 1, false, can)).toBe(false);
    // No nagging where protection itself was not wanted.
    for (const s of ["none", "key_missing"] as const) expect(showBackupNudge(p(s), 1, false, can)).toBe(false);
  });

  it("says at the next start that a code was never confirmed", () => {
    const can: ProtectionActions = { saveRecovery: async () => null };
    expect(showCodeReminder(p("keyring", true), true, can)).toBe(true);
    expect(showCodeReminder(p("keyring", true), false, can)).toBe(false);
    expect(showCodeReminder(p("key_missing"), true, can)).toBe(false);
    expect(showCodeReminder(p("keyring"), true, {})).toBe(false);
    expect(showCodeReminder(null, true, can)).toBe(false);
  });
});

const later = () => new Promise((r) => setTimeout(r, 0)).then(() => flushSync());

/** The flow as the app makes it, over a store that only knows the flag. */
function make(actions: ProtectionActions, state: ProtectionState = "none") {
  const store = { protection: p(state) as Protection | null, pending: false, saved: [] as boolean[], broken: false };
  const changed = vi.fn((x: Protection) => (store.protection = x));
  const flow = new ProtectionFlow(actions, {
    current: () => store.protection,
    changed,
    pending: () => store.pending,
    remember: async (v) => {
      if (store.broken) throw new Error("The disk is full.");
      store.saved.push((store.pending = v));
    },
  });
  return { flow, store, changed };
}

describe("ProtectionFlow", () => {
  it("marks a code as unconfirmed before there is one, until it is written down", async () => {
    let give = (_: { code: string } | null) => {};
    const { flow, store, changed } = make({ saveRecovery: () => new Promise((r) => (give = r)) }, "keyring");
    const run = flow.recovery();
    await later();
    expect(store.saved).toEqual([true]);
    expect(flow.step).toBe("saving");
    flow.recovery(); // a second click
    give({ code: "ABCD-EFGH" });
    await run;
    expect([flow.step, flow.code]).toEqual(["code", "ABCD-EFGH"]);
    expect(changed).toHaveBeenCalledWith(p("keyring", true));
    for (const f of ["ask", "help", "leave", "retry", "protect", "recovery"] as const) flow[f]();
    await later();
    expect([flow.step, flow.code]).toEqual(["code", "ABCD-EFGH"]);
    await flow.written();
    expect([flow.step, flow.code]).toEqual(["idle", ""]);
    expect(store.saved).toEqual([true, false]);
    await flow.written(); // not twice
    expect(store.saved).toEqual([true, false]);
  });

  it("puts the flag back when no file was made", async () => {
    for (const had of [false, true]) {
      const a = make({ saveRecovery: async () => null }, "keyring");
      a.store.pending = had;
      await a.flow.recovery();
      expect([a.flow.step, a.store.pending]).toEqual(["idle", had]);
      const b = make({ saveRecovery: async () => Promise.reject(new Error("The stick is full.")) }, "keyring");
      b.store.pending = had;
      await b.flow.recovery();
      expect([b.flow.step, b.flow.message, b.store.pending]).toEqual(["failed", "The stick is full.", had]);
    }
  });

  it("makes no file when the next start couldn't remind of its code", async () => {
    const saveRecovery = vi.fn(async () => ({ code: "ABCD" }));
    const { flow, store, changed } = make({ saveRecovery }, "keyring");
    store.broken = true;
    await flow.recovery();
    expect(saveRecovery).not.toHaveBeenCalled();
    expect(changed).not.toHaveBeenCalled();
    expect([flow.step, flow.code, flow.unchanged, flow.unseen]).toEqual(["failed", "", true, true]);
    expect(flow.message).toMatch(/made no recovery file\. The disk is full\./);
    store.broken = false;
    await flow.retry();
    expect([flow.step, flow.code, store.saved]).toEqual(["code", "ABCD", [true]]);
  });

  it("goes on when the reminder is there already, and shows the code whatever happens to the flag then", async () => {
    const { flow, store } = make({ saveRecovery: async () => ((store.broken = true), { code: "ABCD" }) }, "keyring");
    await flow.recovery();
    expect([flow.step, flow.code, store.pending]).toEqual(["code", "ABCD", true]);
    await flow.written(); // it can't be unset: the next start asks once more
    expect([flow.step, flow.code, store.pending]).toEqual(["idle", "", true]);
    await flow.recovery();
    expect([flow.step, flow.code]).toEqual(["code", "ABCD"]);
  });

  it("opens locked messages once at a time, and forgets what was typed when it opened them", async () => {
    const calls: (string | undefined)[] = [];
    let give = (_: UnlockResult) => {};
    const opened = vi.fn(async () => {});
    const flow = new ProtectionFlow(
      { unlock: (pass) => (calls.push(pass), new Promise((r) => (give = r))) },
      { current: () => null, changed: () => {}, pending: () => false, remember: async () => {}, opened },
    );
    flow.passphrase = "three calm";
    const wrong = flow.unlock();
    expect(flow.step).toBe("opening");
    flow.unlock(); // a second Enter
    flow.leave(); // no way out of it half-way
    expect([calls, flow.passphrase]).toEqual([["three calm"], "three calm"]);
    give({ ok: false, locked: true });
    await wrong;
    // Wrong: it stays, to be corrected.
    expect([flow.step, flow.passphrase, flow.message]).toEqual(["idle", "three calm", words.wrongPassphrase]);
    expect(opened).not.toHaveBeenCalled();
    flow.passphrase = "three calm whales";
    const right = flow.unlock();
    expect(flow.message).toBe("");
    give({ ok: true });
    await right;
    expect([flow.step, flow.passphrase, flow.repeat]).toEqual(["idle", "", ""]);
    expect(opened).toHaveBeenCalledTimes(1);
    expect(calls).toEqual(["three calm", "three calm whales"]);
  });

  it("never stores the code", async () => {
    const { flow, store } = make({ saveRecovery: async () => ({ code: "SECRET-CODE" }) }, "keyring");
    const logs = (["log", "info", "warn", "error", "debug"] as const).map((k) => vi.spyOn(console, k));
    await flow.recovery();
    await flow.written();
    expect(JSON.stringify(store)).not.toContain("SECRET");
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain("SECRET");
    for (const l of logs) expect(l).not.toHaveBeenCalled();
    vi.restoreAllMocks();
  });

  it("keeps a passphrase while it works, and after a failure, until it is used or given up", async () => {
    let give = (_: ProtectResult) => {};
    const { flow } = make({ protect: () => new Promise((r) => (give = r)) });
    flow.step = "passphrase";
    flow.passphrase = flow.repeat = "three calm whales";
    const unwatch = flow.watch();
    const run = flow.protect();
    unwatch(); // Settings closed half-way through
    flow.leave();
    expect([flow.step, flow.passphrase]).toEqual(["working", "three calm whales"]);
    give({ ok: false, message: "The disk is full.", unchanged: true });
    await run;
    expect([flow.step, flow.unseen]).toEqual(["failed", true]);
    flow.retry();
    expect([flow.step, flow.repeat]).toEqual(["passphrase", "three calm whales"]);
    const again = flow.protect();
    give({ ok: true, protection: p("passphrase") });
    await again;
    expect([flow.step, flow.passphrase, flow.repeat]).toEqual(["done", "", ""]);
    flow.leave();
    expect([flow.step, flow.unseen]).toEqual(["idle", false]);
    flow.step = "passphrase";
    flow.passphrase = "three calm whales";
    flow.leave();
    expect(flow.passphrase).toBe("");
  });

  it("protects only with a passphrase that was typed twice", async () => {
    const protect = vi.fn(async (): Promise<ProtectResult> => ({ ok: true, protection: p("passphrase") }));
    const { flow } = make({ protect });
    flow.step = "passphrase";
    for (const [a, b] of [["short", "short"], ["three calm whales", "three calm whale"]]) {
      [flow.passphrase, flow.repeat] = [a, b];
      await flow.protect();
    }
    expect(protect).not.toHaveBeenCalled();
  });

  it("forgets questions and answers that were seen, nothing else", () => {
    const { flow } = make({});
    for (const [step, after] of [["confirm", "idle"], ["done", "idle"], ["back-in", "idle"], ["passphrase", "passphrase"], ["working", "working"], ["failed", "failed"], ["code", "code"]] as const) {
      flow.step = step;
      flow.unseen = true;
      const [one, two] = [flow.watch(), flow.watch()];
      expect(flow.unseen).toBe(false);
      one();
      expect(flow.step).toBe(step);
      two();
      expect(flow.step).toBe(after);
    }
  });
});

describe("the one-time code", () => {
  let done: (() => void) | undefined;
  afterEach(() => done?.());
  async function show() {
    const target = document.createElement("div");
    document.body.append(target);
    const onwritten = vi.fn();
    const c = mount(RecoveryCode, { target, props: { code: "ABCD-EFGH", onwritten } });
    flushSync();
    await later();
    done = () => {
      unmount(c);
      target.remove();
    };
    const dialog = target.querySelector("dialog")!;
    const button = (t: string) => [...target.querySelectorAll("button")].find((b) => b.textContent === t)!;
    return { target, dialog, button, onwritten };
  }

  it("holds against everything but the one button", async () => {
    const { target, dialog, button, onwritten } = await show();
    expect(document.activeElement!.textContent).toBe("ABCD-EFGH"); // not a button: Enter does nothing
    expect(target.querySelector('[aria-label="Close"]')).toBeNull();
    for (let i = 0; i < 3; i++) {
      const esc = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
      document.activeElement!.dispatchEvent(esc);
      expect(esc.defaultPrevented).toBe(true);
      const cancel = new Event("cancel", { cancelable: true });
      dialog.dispatchEvent(cancel);
      expect(cancel.defaultPrevented).toBe(true);
    }
    dialog.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    dialog.close(); // a browser that closes it anyway
    flushSync();
    expect(dialog.open).toBe(true);
    expect(target.querySelector('[role="alert"]')!.textContent).toContain("Write the code down first");
    await new Promise((r) => setTimeout(r, 150));
    expect(onwritten).not.toHaveBeenCalled();
    button("I wrote it down").click();
    await new Promise((r) => setTimeout(r, 150));
    expect(onwritten).toHaveBeenCalledTimes(1);
  });

  it("copies on request, and says who can read it before that", async () => {
    const { target, button } = await show();
    expect(target.textContent).toContain(words.copied);
    expect(copySecret).not.toHaveBeenCalled();
    button("Copy").click();
    await later();
    expect(copySecret).toHaveBeenCalledWith("ABCD-EFGH");
    expect(button("Copied")).toBeDefined();
    copySecret.mockResolvedValueOnce(false);
    button("Copied").click();
    await later();
    expect(target.textContent).toContain("Couldn't copy");
  });
});

describe("what shows in the window", () => {
  let done: (() => void) | undefined;
  afterEach(() => done?.());
  function put(component: unknown, props: object) {
    const target = document.createElement("div");
    document.body.append(target);
    const c = mount(component as never, { target, props: props as never });
    flushSync();
    done = () => {
      unmount(c);
      target.remove();
    };
    const click = (t: string) => [...target.querySelectorAll("button")].find((b) => b.textContent === t)!.click();
    return { target, click };
  }

  it("follows the work while no card is open", async () => {
    const { flow } = make({});
    const onopen = vi.fn();
    const { target, click } = put(ProtectionNotice, { flow, onopen });
    const at = (step: typeof flow.step) => {
      flow.step = step;
      flushSync();
      return target.textContent!;
    };
    expect(at("working")).toContain("Leave Beluga open");
    expect(target.querySelector("button")).toBeNull();
    expect(at("passphrase")).toContain("Choose a passphrase");
    click("Choose one");
    expect(onopen).toHaveBeenCalledTimes(1);
    expect(at("failed")).toContain("didn't work");
    expect(at("done")).toContain("Done.");
    click("OK");
    expect(flow.step).toBe("idle");
  });

  it("asks for a new file, or takes the word that the code is there", () => {
    const [onsave, onhave, ondismiss] = [vi.fn(), vi.fn(), vi.fn()];
    const a = put(BackupNudge, { reminder: true, onsave, onhave, ondismiss });
    expect(a.target.textContent).toContain(words.reminder);
    a.click("Save a new one");
    a.click("I have the code");
    a.click("Not now");
    for (const f of [onsave, onhave, ondismiss]) expect(f).toHaveBeenCalledTimes(1);
    done!();
    const b = put(BackupNudge, { onsave, ondismiss });
    expect(b.target.textContent).toContain(words.nudge);
    expect(b.target.textContent).not.toContain("I have the code");
  });
});

describe("ProtectionCard", () => {
  let done: (() => void) | undefined;
  afterEach(() => done?.());
  function show(protection: Protection, actions: ProtectionActions, onchanged = vi.fn()) {
    const target = document.createElement("div");
    document.body.append(target);
    const props = $state({ protection, flow: new ProtectionFlow(actions, { current: () => protection, changed: onchanged, pending: () => false, remember: async () => {} }) });
    let c = mount(ProtectionCard, { target, props });
    flushSync();
    /** What a tab change does. */
    const remount = () => {
      unmount(c);
      c = mount(ProtectionCard, { target, props });
      flushSync();
    };
    done = () => {
      unmount(c);
      target.remove();
    };
    const button = (name: string) => [...target.querySelectorAll("button")].find((b) => b.textContent === name);
    const click = async (name: string) => {
      button(name)!.click();
      flushSync();
      await new Promise((r) => setTimeout(r, 0));
      flushSync();
    };
    return { target, button, click, onchanged, remount, flow: props.flow };
  }

  it("offers nothing the app can't do", () => {
    expect(show(p("none"), {}).button("Protect this computer")).toBeUndefined();
    done!();
    expect(show(p("keyring"), {}).target.querySelector("button")).toBeNull();
  });

  it("asks first, shows progress, then success", async () => {
    let finish = (_: ProtectResult) => {};
    const protect = vi.fn(() => new Promise<ProtectResult>((r) => (finish = r)));
    const { target, click, onchanged, remount } = show(p("none"), { protect });
    await click("Protect this computer");
    expect(protect).not.toHaveBeenCalled();
    expect(target.textContent).toContain("already here");
    await click("Not now");
    expect(target.textContent).toContain("Not protected");
    await click("Protect this computer");
    await click("Protect now");
    expect(protect).toHaveBeenCalledWith(undefined);
    expect(target.querySelector("progress")).not.toBeNull();
    remount(); // a tab change doesn't lose it
    expect(target.querySelector("progress")).not.toBeNull();
    finish({ ok: true, protection: p("keyring") });
    await new Promise((r) => setTimeout(r, 0));
    flushSync();
    expect(target.textContent).toContain("Your messages and contacts are locked on this computer.");
    expect(onchanged).toHaveBeenCalledWith(p("keyring"));
  });

  it("says nothing changed only when the node says so", async () => {
    for (const [unchanged, reject] of [[true, false], [false, false], [false, true]]) {
      const protect = async (): Promise<ProtectResult> => {
        if (reject) throw new Error("no answer");
        return { ok: false, message: "The disk is full.", unchanged };
      };
      const { target, click, onchanged } = show(p("none"), { protect });
      await click("Protect this computer");
      await click("Protect now");
      expect(target.textContent!.includes("Nothing changed")).toBe(unchanged);
      expect(target.textContent).toContain(reject ? "no answer" : "The disk is full.");
      expect(onchanged).not.toHaveBeenCalled();
      done!();
    }
    done = undefined;
  });

  it("asks for a passphrase only when the computer can't keep the key", async () => {
    const protect = vi.fn(async (pass?: string): Promise<ProtectResult> => (pass ? { ok: true, protection: p("passphrase") } : { ok: false, needsPassphrase: true }));
    const { target, button, click } = show(p("none"), { protect });
    await click("Protect this computer");
    await click("Protect now");
    const [a, b] = target.querySelectorAll("input");
    const set = (i: HTMLInputElement, v: string) => {
      i.value = v;
      i.dispatchEvent(new Event("input", { bubbles: true }));
      flushSync();
    };
    set(a, "three calm whales");
    set(b, "three calm whale");
    expect(button("Protect now")!.disabled).toBe(true);
    expect(target.textContent).toContain("don't match");
    set(b, "three calm whales");
    await click("Protect now");
    expect(protect).toHaveBeenLastCalledWith("three calm whales");
    expect(target.textContent).toContain("Done.");
    expect(target.innerHTML).not.toContain("three calm whales");
  });

  it("leaves the code to the app, whatever happens to the card", async () => {
    const { target, click, remount, flow } = show(p("keyring"), { saveRecovery: async () => ({ code: "ABCD-EFGH" }) });
    await click("Save a recovery file");
    expect(target.textContent).not.toContain("ABCD-EFGH");
    remount();
    expect([flow.step, flow.code]).toEqual(["code", "ABCD-EFGH"]);
  });

  it("keeps a typed passphrase over a tab change, and the keyboard in the card", async () => {
    const protect = async (): Promise<ProtectResult> => ({ ok: false, needsPassphrase: true });
    const { target, click, remount } = show(p("none"), { protect });
    const start = [...target.querySelectorAll("button")].find((b) => b.textContent === "Protect this computer")!;
    start.focus();
    await click("Protect this computer");
    expect(document.activeElement!.textContent).toBe("Protect now");
    await click("Protect now");
    expect(document.activeElement!.tagName).toBe("INPUT");
    const first = target.querySelector("input")!;
    first.value = "three calm whales";
    first.dispatchEvent(new Event("input", { bubbles: true }));
    remount();
    expect(target.querySelector("input")!.value).toBe("three calm whales");
    await click("Not now");
    await click("Protect this computer");
    await click("Protect now");
    expect(target.querySelector("input")!.value).toBe("");
  });

  it("explains the way back in when the key is missing", async () => {
    const { target, click } = show(p("key_missing"), {});
    await click("How to get back in");
    expect(target.textContent).toContain("recovery file");
  });

  it("says protecting takes a few seconds when offered, and separates Try again from passphrase on locked screens", async () => {
    const a = show(p("none"), { protect: async () => ({ ok: true, protection: p("keyring") }) });
    expect(a.target.textContent).toContain("Takes a few seconds.");
    done!();
    const unlock = vi.fn(async () => ({ ok: false as const, locked: true as const }));
    const b = show(p("key_missing"), { unlock });
    expect(b.target.querySelector("input")).toBeNull();
    expect(b.button("Try again")).toBeDefined();
    expect(b.button("I have a passphrase")?.getAttribute("aria-expanded")).toBe("false");
    await b.click("I have a passphrase");
    const input = b.target.querySelector<HTMLInputElement>("input")!;
    expect(input).not.toBeNull();
    input.value = "three calm whales";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    await b.click("I have a passphrase"); // closing clears the typed passphrase
    expect(b.target.querySelector("input")).toBeNull();
    expect(b.flow.passphrase).toBe("");
  });
});
