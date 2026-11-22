import { describe, expect, it } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import Conversation from "./Conversation.svelte";
import type { Contact, Message } from "./chat";

const alice: Contact = { node_id: "a", short: "aaaaaaaaaaaaaaaa", name: "Alice", verified: false, online: false };

describe("Conversation", () => {
  it("renders contact text as text and explains pending", async () => {
    const evil = '<img src=x onerror="alert(1)">';
    const messages: Message[] = [
      { id: "1", contact: alice.short, outgoing: false, text: evil, sent_at_ms: 1, state: "received" },
      { id: "2", contact: alice.short, outgoing: true, text: "hi", sent_at_ms: 2, state: "pending" },
    ];
    const sent: string[] = [];
    const target = document.createElement("div");
    document.body.append(target);
    const c = mount(Conversation, {
      target,
      props: { contact: alice, messages, disabled: false, onsend: async (t: string) => (sent.push(t), true) },
    });
    flushSync();
    expect(target.querySelector(".log img")).toBeNull();
    expect(target.querySelector(".bubble")?.textContent).toBe(evil);
    expect(target.textContent).toContain("Waiting for Alice to come online");

    const ta = target.querySelector("textarea")!;
    ta.value = "  hello  ";
    ta.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    await new Promise((r) => setTimeout(r, 0));
    flushSync();
    expect(sent).toEqual(["hello"]);
    expect(ta.value).toBe("");
    unmount(c);
  });
});
