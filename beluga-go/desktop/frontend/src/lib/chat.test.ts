import { describe, expect, it } from "vitest";
import {
  applyEvent,
  emptyState,
  mergeHistory,
  removeContact,
  upsertContact,
  answerOffer,
  totalUnread,
  transfersFor,
  select,
  sortContacts,
  stateLabel,
  upsertMessage,
  type ChatState,
  type Contact,
  type Message,
} from "./chat";

const alice: Contact = { node_id: "a", short: "aaaaaaaaaaaaaaaa", name: "Alice", verified: false, online: false };
const bob: Contact = { node_id: "b", short: "bbbbbbbbbbbbbbbb", name: "Bob", verified: true, online: true };
const msg = (id: string, at: number, over: Partial<Message> = {}): Message => ({
  id, contact: alice.short, outgoing: false, text: id, sent_at_ms: at, state: "received", ...over,
});

describe("chat state", () => {
  it("sorts online contacts first, then by name", () => {
    expect(sortContacts([alice, bob, { ...alice, short: "c", name: "", online: false }]).map((c) => c.short))
      .toEqual([bob.short, alice.short, "c"]);
  });

  it("upserts by ID and keeps send order", () => {
    let l = upsertMessage([], msg("m2", 20));
    l = upsertMessage(l, msg("m1", 10));
    l = upsertMessage(l, msg("m2", 20, { state: "delivered" }));
    expect(l.map((m) => [m.id, m.state])).toEqual([["m1", "received"], ["m2", "delivered"]]);
  });

  it("counts unread only for conversations not open", () => {
    let s = { ...emptyState(), contacts: [alice, bob] };
    s = applyEvent(s, { type: "chat.message", message: msg("m1", 1) });
    expect(s.unread[alice.short]).toBe(1);
    s = select(s, alice.short);
    expect(s.unread[alice.short]).toBeUndefined();
    s = applyEvent(s, { type: "chat.message", message: msg("m2", 2) });
    expect(s.unread[alice.short]).toBeUndefined();
    expect(s.history[alice.short]).toHaveLength(2);
  });

  it("follows presence, added and removed contacts", () => {
    let s = { ...emptyState(), contacts: [alice] };
    s = applyEvent(s, { type: "contact.presence", short: alice.short, online: true });
    expect(s.contacts[0].online).toBe(true);
    s = applyEvent(s, { type: "contact.added", contact: bob });
    s = select(s, bob.short);
    s = applyEvent(s, { type: "contact.removed", contact: bob });
    expect(s.contacts.map((c) => c.short)).toEqual([alice.short]);
    expect(s.selected).toBeNull();
  });

  it("keeps events that arrived while history loaded", () => {
    let s = applyEvent(emptyState(), { type: "chat.message", message: msg("live", 30) });
    s = mergeHistory(s, alice.short, [msg("old", 10)]);
    expect(s.history[alice.short].map((m) => m.id)).toEqual(["old", "live"]);
    expect(s.loaded[alice.short]).toBe(true);
  });

  it("upserts a contact (verify) and removes it with its conversation", () => {
    let s = { ...emptyState(), contacts: [alice, bob] };
    s = upsertContact(s, { ...alice, verified: true });
    expect(s.contacts.find((c) => c.short === alice.short)?.verified).toBe(true);
    expect(s.contacts).toHaveLength(2);
    s = applyEvent(s, { type: "chat.message", message: msg("m", 1) });
    s = select(s, alice.short);
    s = removeContact(s, alice.short);
    expect(s.contacts.map((c) => c.short)).toEqual([bob.short]);
    expect(s.history[alice.short]).toBeUndefined();
    expect(s.selected).toBeNull();
    expect(removeContact(s, alice.short)).toEqual(s); // the contact.removed event after our own remove is harmless
  });

  it("follows a file offer through accept, progress and done", () => {
    let s: ChatState = { ...emptyState(), contacts: [alice, bob], selected: bob.short };
    const t = "0123456789abcdef";
    s = applyEvent(s, { type: "file.offer", transfer: t, short: alice.short, name: "a.iso", size: 100, from: "Alice" });
    expect(transfersFor(s, alice.short)[0].status).toBe("offered");
    expect(totalUnread(s)).toBe(1);
    s = answerOffer(s, t, true);
    s = applyEvent(s, { type: "file.progress", transfer: t, direction: "in", done: 40, total: 100 });
    expect(s.transfers[t]).toMatchObject({ status: "active", done: 40, size: 100 });
    s = applyEvent(s, { type: "file.done", transfer: t, direction: "in", short: alice.short, name: "a.iso", size: 100, saved: true });
    expect(s.transfers[t]).toMatchObject({ status: "done", saved: true, done: 100 });
    expect(totalUnread(s)).toBe(2); // the offer and the arrival
  });

  it("learns the contact of a small incoming file only when it is done", () => {
    const t = "1111111111111111";
    let s = applyEvent(emptyState(), { type: "file.progress", transfer: t, direction: "in", done: 1, total: 2 });
    expect(transfersFor(s, alice.short)).toHaveLength(0);
    s = applyEvent(s, { type: "file.done", transfer: t, direction: "in", short: alice.short, name: "x.txt", size: 2 });
    expect(transfersFor(s, alice.short).map((x) => x.name)).toEqual(["x.txt"]);
  });

  it("shows declines, failures and errors", () => {
    const t = "2222222222222222";
    let s = applyEvent(emptyState(), { type: "file.offer", transfer: t, short: alice.short, name: "a", size: 1 });
    s = answerOffer(s, t, false);
    expect(s.transfers[t]).toBeUndefined();
    s = applyEvent(s, { type: "file.started", transfer: t, direction: "out", short: bob.short, name: "b", size: 9 });
    s = applyEvent(s, { type: "file.failed", transfer: t, direction: "out" });
    expect(s.transfers[t].status).toBe("failed");
    s = applyEvent(s, { type: "file.error", short: bob.short, name: "c", error: "transfer failed" });
    expect(transfersFor(s, bob.short).map((x) => [x.name, x.status, x.error])).toEqual([
      ["b", "failed", ""],
      ["c", "failed", "transfer failed"],
    ]);
  });

  it("marks the node stopped", () => {
    expect(applyEvent(emptyState(), { type: "node.stopped", error: "gone" }).stopped).toBe("gone");
  });

  it("explains pending instead of showing an error", () => {
    expect(stateLabel(msg("x", 1, { outgoing: true, state: "pending" }), "Alice")).toBe("Waiting for Alice to come online");
    expect(stateLabel(msg("x", 1), "Alice")).toBe("");
  });
});

// Plan §4: contact text is rendered as text only. {@html} would bypass Svelte's escaping.
describe("security", () => {
  it("uses no {@html} anywhere", () => {
    const sources = import.meta.glob("/src/**/*.svelte", { query: "?raw", import: "default", eager: true });
    expect(Object.keys(sources).length).toBeGreaterThan(0);
    for (const [f, src] of Object.entries(sources)) expect(src as string, f).not.toContain("{@html");
  });
});
