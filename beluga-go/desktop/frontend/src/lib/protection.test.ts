import { afterEach, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import ProtectionCard from "./ProtectionCard.svelte";
import { cardText, firstRunLine, readProtection, showBackupNudge, type Protection, type ProtectionActions, type ProtectResult, type ProtectionState } from "./protection";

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

  it("says it is locked on first run only when it is", () => {
    expect(firstRunLine(p("keyring"))).toBe("Your messages are locked on this computer.");
    for (const x of [p("none"), p("key_missing"), null]) expect(firstRunLine(x)).toBe("");
  });

  it("reminds once, after the first contact, and only when it can help", () => {
    const can: ProtectionActions = { saveRecovery: async () => null };
    expect(showBackupNudge(p("keyring"), 1, false, can)).toBe(true);
    expect(showBackupNudge(p("keyring"), 0, false, can)).toBe(false);
    expect(showBackupNudge(p("keyring"), 1, true, can)).toBe(false);
    expect(showBackupNudge(p("keyring", true), 1, false, can)).toBe(false);
    expect(showBackupNudge(p("keyring", null), 1, false, can)).toBe(false);
    expect(showBackupNudge(p("keyring"), 1, false, {})).toBe(false);
    expect(showBackupNudge(null, 1, false, can)).toBe(false);
  });
});

describe("ProtectionCard", () => {
  let done: (() => void) | undefined;
  afterEach(() => done?.());
  function show(protection: Protection, actions: ProtectionActions, onchanged = vi.fn()) {
    const target = document.createElement("div");
    document.body.append(target);
    const c = mount(ProtectionCard, { target, props: { protection, actions, onchanged } });
    flushSync();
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
    return { target, button, click, onchanged };
  }

  it("offers nothing the app can't do", () => {
    expect(show(p("none"), {}).button("Protect this computer")).toBeUndefined();
    done!();
    expect(show(p("keyring"), {}).target.querySelector("button")).toBeNull();
  });

  it("asks first, shows progress, then success", async () => {
    let finish = (_: ProtectResult) => {};
    const protect = vi.fn(() => new Promise<ProtectResult>((r) => (finish = r)));
    const { target, click, onchanged } = show(p("none"), { protect });
    await click("Protect this computer");
    expect(protect).not.toHaveBeenCalled();
    expect(target.textContent).toContain("already here");
    await click("Not now");
    expect(target.textContent).toContain("Not protected");
    await click("Protect this computer");
    await click("Protect now");
    expect(protect).toHaveBeenCalledWith(undefined);
    expect(target.querySelector("progress")).not.toBeNull();
    finish({ ok: true, protection: p("keyring") });
    await new Promise((r) => setTimeout(r, 0));
    flushSync();
    expect(target.textContent).toContain("Your messages are locked on this computer.");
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

  it("shows the recovery code once", async () => {
    const { target, click } = show(p("keyring"), { saveRecovery: async () => ({ code: "ABCD-EFGH" }) });
    await click("Save a recovery file");
    expect(target.textContent).toContain("ABCD-EFGH");
    await click("I wrote it down");
    expect(target.textContent).not.toContain("ABCD-EFGH");
  });

  it("explains the way back in when the key is missing", async () => {
    const { target, click } = show(p("key_missing"), {});
    await click("How to get back in");
    expect(target.textContent).toContain("recovery file");
  });
});
