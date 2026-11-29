import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { keepFocus } from "./focus";

// jsdom has no layout: every box is where its data-x says.
const real = Element.prototype.getBoundingClientRect;
let stop = () => {};
beforeEach(() => {
  Element.prototype.getBoundingClientRect = function () { return new DOMRect(Number((this as HTMLElement).dataset.x ?? 0), 0, 10, 10); };
  (globalThis as { DOMRect?: unknown }).DOMRect ??= class {
    constructor(public left = 0, public top = 0, public width = 0, public height = 0) {}
  };
  stop = keepFocus();
});
afterEach(() => {
  stop();
  Element.prototype.getBoundingClientRect = real;
  document.body.innerHTML = "";
});
const frame = () => new Promise((r) => setTimeout(r, 40));
const $ = <T extends HTMLElement>(s: string) => document.querySelector<T>(s)!;
const at = () => document.activeElement!.id || document.activeElement!.tagName;

describe("keepFocus", () => {
  it("goes to the nearest control of the closest box that is left", async () => {
    document.body.innerHTML = `<button id="far" data-x="0"></button><div id="list"><button id="a" data-x="300"></button><div id="row"><button id="gone" data-x="100"></button></div><button id="b" data-x="120"></button><button id="c" data-x="101" disabled></button><button id="d" data-x="102" tabindex="-1"></button></div>`;
    $("#gone").focus();
    $("#row").remove();
    await frame();
    expect(at()).toBe("b");
  });

  it("goes back to what opened a dialog that is gone", async () => {
    document.body.innerHTML = `<button id="near" data-x="90"></button><button id="opener" data-x="500"></button><dialog open><button id="in" data-x="100"></button><button id="in2"></button></dialog>`;
    $("#opener").focus();
    $("#in").focus();
    $("#in2").focus();
    $("dialog").remove();
    await frame();
    expect(at()).toBe("opener");
  });

  it("finds a place when a dialog closes and what opened it is gone", async () => {
    document.body.innerHTML = `<div id="box"><button id="opener" data-x="500"></button><button id="near" data-x="480"></button></div><dialog open><button id="in" data-x="100"></button></dialog>`;
    $("#opener").focus();
    $("#in").focus();
    $("#opener").remove(); // the work of the dialog: a deleted theme, a removed contact
    $("dialog").removeAttribute("open");
    $("#in").blur(); // what a browser does when it closes
    await frame();
    $("dialog").remove(); // it has faded out
    await frame();
    expect(at()).toBe("near");
  });

  it("goes back through the dialogs that closed, and never behind one that is open", async () => {
    document.body.innerHTML = `<button id="page" data-x="1"></button><dialog id="outer" open><div id="own"><button id="change" data-x="500"></button><button id="make" data-x="510"></button></div><button id="tab" data-x="90"></button><dialog id="inner" open><button id="in" data-x="100"></button></dialog></dialog>`;
    $("#page").focus();
    $("#change").focus();
    $("#in").focus();
    $("#change").remove();
    $("#inner").removeAttribute("open");
    $("#in").blur();
    await frame();
    expect(at()).toBe("make"); // next to what opened it, not next to where the work was done
    $("#outer").removeAttribute("open");
    $("#make").blur();
    await frame();
    expect(at()).toBe("page");
  });

  it("never lands on what answers, sends or deletes", async () => {
    document.body.innerHTML = `<button id="far" data-x="900"></button><ul><li id="one"><button id="yes" class="primary" data-x="100"></button></li><li><button class="primary" data-x="101"></button><button data-once data-x="99"></button><button class="danger" data-x="98"></button><button type="submit" data-x="97"></button></li></ul>`;
    $("#yes").focus();
    $("#one").remove();
    await frame();
    expect(at()).toBe("far");
  });

  it("lets a held Enter do one thing", () => {
    document.body.innerHTML = `<button id="b"></button><textarea id="t"></textarea>`;
    const press = (id: string, more: object) => $(id).dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true, ...more }));
    expect(press("#b", {})).toBe(true);
    expect(press("#b", { repeat: true })).toBe(false);
    expect(press("#t", { repeat: true })).toBe(false);
    expect(press("#t", { repeat: true, shiftKey: true })).toBe(true);
    expect(press("#b", { repeat: true, key: "ArrowDown" })).toBe(true);
  });

  it("stays inside an open dialog", async () => {
    document.body.innerHTML = `<button id="out" data-x="100"></button><dialog open><p id="p"><button id="gone" data-x="100"></button></p><button id="stay" data-x="400"></button></dialog>`;
    $("#gone").focus();
    $("#p").remove();
    await frame();
    expect(at()).toBe("stay");
  });

  it("waits for a control that is busy, and comes back to it", async () => {
    document.body.innerHTML = `<button id="other"></button><button id="send" data-x="9"></button>`;
    const b = $<HTMLButtonElement>("#send");
    b.focus();
    b.blur(); // what a browser does at its next frame with a control that became disabled
    b.disabled = true;
    await frame();
    expect(at()).toBe("BODY");
    b.disabled = false;
    await frame();
    expect(at()).toBe("send");
  });

  it("never goes into what is switched off", async () => {
    document.body.innerHTML = `<button id="far" data-x="900"></button><div inert><button id="off" data-x="101"></button></div><p id="p"><button id="gone" data-x="100"></button></p>`;
    $("#gone").focus();
    $("#p").remove();
    await frame();
    expect(at()).toBe("far");
  });

  it("remembers what opened a dialog first, whatever came on top of it since", async () => {
    document.body.innerHTML = `<button id="opener" data-x="500"></button><button id="near" data-x="90"></button><dialog id="a" open><button id="in" data-x="100"></button></dialog><dialog id="b" open><button id="top" data-x="91"></button></dialog>`;
    $("#opener").focus();
    $("#in").focus();
    $("#top").focus(); // a second dialog, beside the first in the page
    $("#b").removeAttribute("open");
    $("#top").blur();
    await frame();
    expect(at()).toBe("in");
    $("#a").removeAttribute("open");
    $("#in").blur();
    await frame();
    expect(at()).toBe("opener");
  });

  it("doesn't go behind a dialog that came meanwhile", async () => {
    document.body.innerHTML = `<button id="opener" data-x="100"></button><dialog id="a" open><button id="in" data-x="100"></button></dialog><dialog id="b" open><button id="top" data-x="900"></button></dialog>`;
    $("#opener").focus();
    $("#in").focus();
    $("#a").remove();
    await frame();
    expect(at()).toBe("top");
  });

  it("never goes into what is switched off", async () => {
    document.body.innerHTML = `<button id="far" data-x="900"></button><div inert><button id="off" data-x="101"></button></div><p id="p"><button id="gone" data-x="100"></button></p>`;
    $("#gone").focus();
    $("#p").remove();
    await frame();
    expect(at()).toBe("far");
  });

  it("remembers what opened a dialog first, whatever came on top of it since", async () => {
    document.body.innerHTML = `<button id="opener" data-x="500"></button><button id="near" data-x="90"></button><dialog id="a" open><button id="in" data-x="100"></button></dialog><dialog id="b" open><button id="top" data-x="91"></button></dialog>`;
    $("#opener").focus();
    $("#in").focus();
    $("#top").focus(); // a second dialog, beside the first in the page
    $("#b").removeAttribute("open");
    $("#top").blur();
    await frame();
    expect(at()).toBe("in");
    $("#a").removeAttribute("open");
    $("#in").blur();
    await frame();
    expect(at()).toBe("opener");
  });

  it("doesn't go behind a dialog that came meanwhile", async () => {
    document.body.innerHTML = `<button id="opener" data-x="100"></button><dialog id="a" open><button id="in" data-x="100"></button></dialog><dialog id="b" open><button id="top" data-x="900"></button></dialog>`;
    $("#opener").focus();
    $("#in").focus();
    $("#a").remove();
    await frame();
    expect(at()).toBe("top");
  });

  it("comes back to a busy control that never takes the keyboard from elsewhere", async () => {
    document.body.innerHTML = `<button id="other" data-x="8"></button><button id="save" class="primary" data-x="9"></button>`;
    const b = $<HTMLButtonElement>("#save");
    b.focus();
    b.blur();
    b.disabled = true;
    await frame();
    b.disabled = false;
    await frame();
    expect(at()).toBe("save");
  });

  it("leaves the keyboard alone after a click beside everything, and where it is", async () => {
    document.body.innerHTML = `<button id="a"></button><p id="x"></p><button id="b"></button>`;
    $("#a").focus();
    $("#a").blur();
    await frame();
    $("#x").remove();
    $("#a").remove();
    await frame();
    expect(at()).toBe("BODY");
    $("#b").focus();
    document.body.append(document.createElement("p"));
    await frame();
    expect(at()).toBe("b");
    stop();
    $("#b").remove();
    await frame();
    expect(at()).toBe("BODY");
  });
});
