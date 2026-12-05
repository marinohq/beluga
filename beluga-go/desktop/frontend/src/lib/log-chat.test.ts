import { describe, expect, it } from "vitest";
import { actionsFor, applyEvent, emptyState, preview, quoteOf, removeContact, stateLabel, type ChatState, type Message } from "./chat";

const a = "aaaaaaaaaaaaaaaa";
const m = (id: string, more: Partial<Message> = {}): Message => ({
  id, contact: a, outgoing: true, text: `t${id}`, sent_at_ms: 1, state: "delivered", ...more,
});

describe("conversation log state", () => {
  it("changes a message in place without counting it unread", () => {
    let s: ChatState = { ...emptyState(), history: { [a]: [m("1", { outgoing: false, state: "received" })] } };
    s = applyEvent(s, { type: "chat.updated", message: m("1", { outgoing: false, text: "fixed", edited: true }) });
    expect(s.history[a][0].text).toBe("fixed");
    expect(s.unread[a]).toBeUndefined();
    // An update to a message that isn't loaded adds nothing.
    expect(applyEvent(s, { type: "chat.updated", message: m("9") }).history[a]).toHaveLength(1);
  });

  it("keeps the highest read mark and shows Read up to it", () => {
    let s = applyEvent(emptyState(), { type: "chat.read_by", short: a, lamport: 5 });
    s = applyEvent(s, { type: "chat.read_by", short: a, lamport: 3 });
    expect(s.readBy[a]).toBe(5);
    expect(stateLabel(m("1", { lamport: 5 }), "Al", true, s.readBy[a])).toBe("Read");
    expect(stateLabel(m("2", { lamport: 6 }), "Al", true, s.readBy[a])).toBe("Delivered");
    expect(stateLabel(m("3"), "Al", true, 9)).toBe("Delivered"); // from a 0.2 node: no lamport
    expect(stateLabel(m("4", { state: "read" }), "Al")).toBe("Read");
  });

  it("remembers an older contact, and forgets with the contact", () => {
    let s = { ...emptyState(), contacts: [{ node_id: "", short: a, name: "", verified: false, online: true }] };
    s = applyEvent(s, { type: "chat.too_old", short: a, kind: "read" });
    expect(s.tooOld[a]).toBeUndefined();
    s = applyEvent(s, { type: "chat.too_old", short: a, kind: "react" });
    expect(s.tooOld[a]).toBe(true);
    s = applyEvent(s, { type: "chat.read_by", short: a, lamport: 1 });
    s = removeContact(s, a);
    expect(s.tooOld[a]).toBeUndefined();
    expect(s.readBy[a]).toBeUndefined();
  });

  it("quotes what a reply answers", () => {
    const list = [m("1", { text: "  hello\n  there " }), m("2", { outgoing: false, deleted: true, text: "" })];
    expect(quoteOf(list, "1")).toEqual({ who: "you", text: "hello there" });
    expect(quoteOf(list, "2")).toEqual({ who: "them", text: "Message deleted" });
    expect(quoteOf(list, "gone")?.text).toBe("An earlier message");
    expect(quoteOf(list, "")).toBeNull();
    expect(preview(m("3", { text: "x".repeat(200) }))).toHaveLength(80);
  });

  it("offers edit and delete for both only on own messages", () => {
    expect(actionsFor(m("1"))).toEqual({ reply: true, react: true, edit: true, deleteBoth: true });
    expect(actionsFor(m("1", { outgoing: false }))).toMatchObject({ edit: false, deleteBoth: false, react: true });
    expect(actionsFor(m("1", { sticker: { pack: 0, index: 1 } })).edit).toBe(false);
    const file = { name: "map.png", size: 1, transfer: "t" };
    expect(actionsFor(m("1", { file } as Partial<Message>))).toEqual({ reply: true, react: true, edit: false, deleteBoth: true });
    expect(quoteOf([m("1", { file } as Partial<Message>)], "1")).toEqual({ who: "you", text: "map.png" });
    expect(actionsFor(m("1", { deleted: true }))).toEqual({ reply: false, react: false, edit: false, deleteBoth: false });
    expect(actionsFor(m("1"), true)).toEqual({ reply: true, react: false, edit: false, deleteBoth: false });
  });
});
