import { afterEach, describe, expect, it } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import Conversation from "./Conversation.svelte";
import type { Contact, Message } from "./chat";

const alice: Contact = { node_id: "a", short: "aaaaaaaaaaaaaaaa", name: "Alice", verified: false, online: false };
const bob: Contact = { ...alice, node_id: "b", short: "bbbbbbbbbbbbbbbb", name: "Bob" };
const msg = (id: string, more: Partial<Message> = {}): Message => ({
  id, contact: alice.short, outgoing: false, text: `text ${id}`, sent_at_ms: Date.now(), state: "received", ...more,
});

let done: (() => void) | undefined;
afterEach(() => done?.());

function show(props: Record<string, unknown>) {
  const target = document.createElement("div");
  document.body.append(target);
  const p = $state({ contact: alice, messages: [] as Message[], disabled: false, onsend: async () => true, ...props });
  const c = mount(Conversation, { target, props: p as never });
  flushSync();
  done = () => {
    unmount(c);
    target.remove();
  };
  return { target, p };
}
const settle = async () => {
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
};
function type(target: HTMLElement, text: string) {
  const ta = target.querySelector("textarea")!;
  ta.value = text;
  ta.dispatchEvent(new Event("input", { bubbles: true }));
  flushSync();
  return ta;
}
const enter = (ta: HTMLElement) => ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
/** jsdom has no layout: say where the log is scrolled to. */
function layout(target: HTMLElement, scrollTop: number) {
  const log = target.querySelector(".log-scroll")! as HTMLElement;
  Object.defineProperties(log, { scrollHeight: { value: 1000, configurable: true }, clientHeight: { value: 400, configurable: true } });
  log.scrollTop = scrollTop;
  log.dispatchEvent(new Event("scroll"));
  flushSync();
  return log;
}

describe("Conversation", () => {
  it("renders contact text as text and explains pending", async () => {
    const evil = '<img src=x onerror="alert(1)">';
    const sent: string[] = [];
    const { target } = show({
      messages: [msg("1", { text: evil }), msg("2", { outgoing: true, text: "hi", state: "pending" })],
      onsend: async (t: string) => (sent.push(t), true),
    });
    expect(target.querySelector(".log img")).toBeNull();
    expect(target.querySelector(".bubble")?.textContent).toBe(evil);
    expect(target.textContent).toContain("Waiting for Alice to come online");
    expect(target.textContent).toContain("Beluga keeps trying while it is open.");
    expect(target.querySelectorAll(".wait-hint")).toHaveLength(1);

    const ta = type(target, "  hello  ");
    enter(ta);
    await settle();
    expect(sent).toEqual(["hello"]);
    expect(ta.value).toBe("");
  });

  it("keeps a draft with its own contact", async () => {
    const { target, p } = show({});
    type(target, "for Alice only");
    p.contact = bob;
    flushSync();
    expect(target.querySelector("textarea")!.value).toBe("");
    type(target, "for Bob");
    p.contact = alice;
    flushSync();
    expect(target.querySelector("textarea")!.value).toBe("for Alice only");
  });

  it("sends to the contact it was written to, even if the conversation changes meanwhile", async () => {
    let finish = (_: boolean) => {};
    const { target, p } = show({ onsend: () => new Promise<boolean>((r) => (finish = r)) });
    enter(type(target, "slow one"));
    p.contact = bob;
    flushSync();
    type(target, "typing to Bob");
    finish(true);
    await settle();
    expect(target.querySelector("textarea")!.value).toBe("typing to Bob");
    p.contact = alice;
    flushSync();
    expect(target.querySelector("textarea")!.value).toBe("");
  });

  it("separates days and shows the time once per run", () => {
    const t = Date.now();
    const { target } = show({ messages: [msg("1", { sent_at_ms: t - 2 * 86_400_000 }), msg("2", { sent_at_ms: t }), msg("3", { sent_at_ms: t })] });
    expect(target.querySelectorAll(".day")).toHaveLength(2);
    expect(target.querySelectorAll(".msg .meta")).toHaveLength(2);
    expect(target.querySelectorAll(".msg.cont")).toHaveLength(1);
  });

  it("animates a new message, never the history", async () => {
    const { target, p } = show({ messages: [msg("1"), msg("2")], loaded: false });
    expect(target.querySelector(".arrive")).toBeNull();
    p.messages = [msg("0", { sent_at_ms: 1 }), ...p.messages];
    (p as unknown as { loaded: boolean }).loaded = true;
    flushSync();
    expect(target.querySelector(".arrive")).toBeNull();
    p.messages = [...p.messages, msg("3")];
    flushSync();
    expect([...target.querySelectorAll(".arrive")].map((e) => e.textContent)).toHaveLength(1);
    expect(target.querySelector(".arrive")!.textContent).toContain("text 3");
    // A delivery state a moment later doesn't cut the animation short.
    p.messages = p.messages.map((m) => ({ ...m, state: "received" }));
    flushSync();
    expect(target.querySelectorAll(".arrive")).toHaveLength(1);
    p.contact = bob;
    p.messages = [msg("9")];
    flushSync();
    expect(target.querySelector(".arrive")).toBeNull();
  });

  it("follows new messages at the bottom, offers a pill when reading back", async () => {
    const { target, p } = show({ messages: [msg("1")] });
    await settle();
    let log = layout(target, 600);
    p.messages = [...p.messages, msg("2")];
    flushSync();
    await settle();
    expect(log.scrollTop).toBe(1000);
    expect(target.querySelector(".new-pill")).toBeNull();

    log = layout(target, 100);
    p.messages = [...p.messages, msg("3")];
    flushSync();
    await settle();
    expect(log.scrollTop).toBe(100);
    const pill = target.querySelector<HTMLButtonElement>(".new-pill")!;
    expect(pill.textContent).toContain("1 new message");
    p.messages = [...p.messages, msg("4")];
    flushSync();
    expect(pill.textContent).toContain("2 new messages");
    pill.click();
    flushSync();
    await settle();
    expect(log.scrollTop).toBe(1000);
    expect(target.querySelector(".new-pill")).toBeNull();

    layout(target, 100); // your own message always brings you down
    p.messages = [...p.messages, msg("5", { outgoing: true })];
    flushSync();
    await settle();
    expect(log.scrollTop).toBe(1000);
  });

  it("keeps Rename and Remove in a menu", async () => {
    const ran: string[] = [];
    const { target } = show({ onremove: () => ran.push("remove"), onrename: () => ran.push("rename") });
    expect(target.querySelector(".log-scroll")!.getAttribute("tabindex")).toBe("0");
    expect(target.textContent).not.toContain("Remove");
    const more = target.querySelector<HTMLButtonElement>('button[aria-haspopup="menu"]')!;
    more.click();
    flushSync();
    await settle();
    const items = [...target.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
    expect(items.map((i) => i.textContent)).toEqual(["Rename", "Remove"]);
    expect(document.activeElement).toBe(items[0]);
    items[0].dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    expect(document.activeElement).toBe(items[1]);
    items[1].dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    flushSync();
    expect(target.querySelector('[role="menu"]')).toBeNull();
    expect(document.activeElement).toBe(more);
    more.click();
    flushSync();
    target.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')[1].click();
    expect(ran).toEqual(["remove"]);
  });

  it("replies, edits, reacts and shows the log's marks", async () => {
    const sent: [string, string][] = [];
    const edits: string[] = [];
    const reacts: string[] = [];
    const { target } = show({
      messages: [
        msg("1", { text: "question?", reactions: { theirs: "🐋" } }),
        msg("2", { outgoing: true, text: "answer", state: "delivered", lamport: 4, reply_to: "1", edited: true }),
        msg("3", { deleted: true, text: "" }),
      ],
      readUpTo: 4,
      onsend: async (t: string, r: string) => (sent.push([t, r]), true),
      onedit: async (_m: Message, t: string) => (edits.push(t), true),
      onreact: (_m: Message, e: string) => reacts.push(e),
    });
    const items = target.querySelectorAll(".msg");
    expect(items[1].querySelector(".quote")?.textContent).toContain("question?");
    expect(items[1].textContent).toContain("edited");
    expect(items[1].textContent).toContain("Read");
    expect(items[0].querySelector(".reactions")?.textContent).toContain("🐋");
    expect(items[2].textContent).toContain("Message deleted");
    expect(items[2].querySelector(".msg-actions")?.textContent).not.toContain("Reply");

    const open = (i: number, label: string) => {
      (items[i].querySelector(".msg-actions button") as HTMLButtonElement).click();
      flushSync();
      const item = [...items[i].querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent === label);
      expect(item, label).toBeTruthy();
      item!.click();
      flushSync();
    };
    open(0, "Reply");
    expect(target.querySelector(".compose-bar")?.textContent).toContain("Replying to Alice");
    enter(type(target, "yes"));
    await settle();
    expect(sent).toEqual([["yes", "1"]]);
    expect(target.querySelector(".compose-bar")).toBeNull();

    open(1, "Edit");
    expect(target.querySelector("textarea")!.value).toBe("answer");
    enter(type(target, "better answer"));
    await settle();
    expect(edits).toEqual(["better answer"]);

    open(0, "React");
    (target.querySelector(".picker button") as HTMLButtonElement).click();
    flushSync();
    expect(reacts).toEqual(["👍"]);
    expect(target.querySelector(".picker")).toBeNull();
  });

  it("says when the contact's Beluga can't take changes", () => {
    const { target } = show({ messages: [msg("1", { outgoing: true, state: "delivered" })], tooOld: true });
    expect(target.textContent).toContain("Beluga is older");
    (target.querySelector(".msg-actions button") as HTMLButtonElement).click();
    flushSync();
    const labels = [...target.querySelectorAll('[role="menuitem"]')].map((b) => b.textContent);
    expect(labels).toEqual(["Reply", "Delete on this computer"]);
  });

  it("links http and https in a message as text, and opens them outside the page", () => {
    const opened: string[] = [];
    const evil = 'see https://example.org/a?b=<img src=x> or javascript:alert(1) or https://аpple.example/';
    const { target } = show({ messages: [msg("1", { text: evil })], onlink: (u: string) => opened.push(u) });
    const links = [...target.querySelectorAll<HTMLElement>('.bubble [role="link"]')];
    expect(links.map((l) => l.textContent)).toEqual(["https://example.org/a?b=", "https://аpple.example/"]);
    expect(target.querySelector(".bubble img, .bubble a")).toBeNull(); // no address the webview itself could load
    expect(links[0].title).toBe("Opens example.org in your browser");
    // Letters that only look like another site's: the real one is in view.
    expect(target.querySelector(".link-host")?.textContent).toMatch(/opens xn--/);
    links[0].click();
    links[1].dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    expect(opened).toEqual(["https://example.org/a?b=", expect.stringMatching(/^https:\/\/xn--/)]);
  });

  it("keeps an answer's quote inside its bubble, and the text as it was written", () => {
    const { target } = show({ messages: [msg("1", { text: "question?" }), msg("2", { text: "two\n  lines", reply_to: "1" })] });
    const b = target.querySelectorAll(".msg")[1].querySelector(".bubble")!;
    expect(b.querySelector(".quote")?.textContent).toContain("question?");
    expect(b.querySelector("p")?.textContent).toBe("two\n  lines");
  });

  it("says why messages wait once for the conversation, and stops when they went", () => {
    const { target, p } = show({ messages: [msg("1", { outgoing: true, state: "pending" }), msg("2", { outgoing: true, state: "pending" })] });
    expect(target.querySelector(".wait-note")?.textContent).toContain("2 messages wait for Alice to come online.");
    Object.assign(p, { stopped: true });
    flushSync();
    expect(target.querySelector(".wait-note")?.textContent).toContain("until you restart Beluga");
    p.messages = [msg("1", { outgoing: true, state: "delivered" })];
    flushSync();
    expect(target.querySelector(".wait-note")).toBeNull();
    expect(target.querySelector(".meta .glyph")).not.toBeNull();
  });
});
