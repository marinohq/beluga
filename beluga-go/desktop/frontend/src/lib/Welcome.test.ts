import { describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";

vi.mock("./node", () => ({
  setName: vi.fn(async (name: string) => ({ name: name.trim(), short: "aaaaaaaaaaaaaaaa" })),
  errorText: (e: unknown) => String(e),
}));
import Welcome from "./Welcome.svelte";
import * as node from "./node";

const settle = async () => {
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
};

describe("Welcome", () => {
  it("saves the name, then offers the first invite", async () => {
    const named: string[] = [];
    const done: string[] = [];
    const target = document.createElement("div");
    document.body.append(target);
    const c = mount(Welcome, {
      target,
      props: { name: "", onnamed: (i: node.Info) => named.push(i.name), ondone: (n: string) => done.push(n) },
    });
    flushSync();
    const input = target.querySelector<HTMLInputElement>("#welcome-name")!;
    expect(document.activeElement).toBe(input);
    const cont = [...target.querySelectorAll("button")].find((b) => b.textContent === "Continue")!;
    expect(cont.disabled).toBe(true);
    input.value = " Ana ";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    target.querySelector("form")!.requestSubmit();
    await settle();
    expect(node.setName).toHaveBeenCalledWith(" Ana ");
    expect(named).toEqual(["Ana"]);
    expect(target.querySelector("h1")?.textContent).toBe("Add your first friend");
    [...target.querySelectorAll("button")].find((b) => b.textContent === "Invite a friend")!.click();
    expect(done).toEqual(["invite"]);
    unmount(c);
  });

  it("can be skipped without a name", () => {
    const done: string[] = [];
    const target = document.createElement("div");
    document.body.append(target);
    const c = mount(Welcome, { target, props: { name: "", onnamed: () => {}, ondone: (n: string) => done.push(n) } });
    flushSync();
    [...target.querySelectorAll("button")].find((b) => b.textContent === "Skip")!.click();
    expect(done).toEqual(["later"]);
    unmount(c);
  });

  it("says in one line how the computer is protected, and offers to protect it once", () => {
    for (const [protection, can] of [["", false], ["Your messages are locked on this computer.", false], ["Anyone can read them.", true]] as const) {
      const onprotect = vi.fn();
      const target = document.createElement("div");
      document.body.append(target);
      const c = mount(Welcome, { target, props: { name: "", protection, onprotect: can ? onprotect : undefined, onnamed: () => {}, ondone: () => {} } });
      flushSync();
      expect(target.querySelector(".welcome-protect span")?.textContent ?? "").toBe(protection);
      expect(target.textContent!.includes("Takes a few seconds.")).toBe(can);
      const b = [...target.querySelectorAll("button")].find((x) => x.textContent === "Protect this computer");
      expect(!!b).toBe(can);
      b?.click();
      expect(onprotect).toHaveBeenCalledTimes(can ? 1 : 0);
      unmount(c);
    }
  });
});
