import { describe, expect, it } from "vitest";
import {
  applyEvent,
  displayName,
  emptyState,
  mergeHistory,
  removeContact,
  upsertContact,
  answerOffer,
  dismissTransfer,
  isExecutableName,
  totalUnread,
  transfersFor,
  select,
  sortContacts,
  stateGlyph,
  stateLabel,
  unreadPreview,
  waitingNote,
  progressOf,
  mediaURL,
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

  it("upserts by ID in the order of arrival, whatever the sender's clock says", () => {
    let l = upsertMessage([], msg("m1", 20));
    l = upsertMessage(l, msg("from2100", Date.UTC(2100, 0)));
    l = upsertMessage(l, msg("m2", 30));
    l = upsertMessage(l, msg("m3", 10));
    l = upsertMessage(l, msg("m1", 20, { state: "delivered" }));
    expect(l.map((m) => [m.id, m.state])).toEqual([["m1", "delivered"], ["from2100", "received"], ["m2", "received"], ["m3", "received"]]);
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

  it("follows the invites the node keeps trying", () => {
    const waiting = { short: bob.short, name: "Bob", since_ms: 1, expires_ms: 2 };
    let s = applyEvent(emptyState(), { type: "contact.pending", pending: [waiting] });
    expect(s.pending).toEqual([waiting]);
    // The node leaves the field out once the list is empty.
    expect(applyEvent(s, { type: "contact.pending" }).pending).toEqual([]);
    // Added at last: the contact replaces its waiting row, even before the new list arrives.
    s = applyEvent(s, { type: "contact.added", contact: bob });
    expect(s.pending).toEqual([]);
    expect(s.contacts.map((c) => c.short)).toEqual([bob.short]);
    s = applyEvent({ ...s, pending: [waiting] }, { type: "contact.add_failed", short: bob.short, error: "invite expired" });
    expect(s.pending).toEqual([]);
  });

  it("follows presence, added and removed contacts", () => {
    let s = { ...emptyState(), contacts: [alice] };
    s = applyEvent(s, { type: "contact.presence", short: alice.short, online: true });
    expect(s.contacts[0].online).toBe(true);
    s = applyEvent(s, { type: "contact.added", contact: bob });
    s = select(s, bob.short);
    s = applyEvent(s, { type: "contact.updated", contact: { ...bob, name: "Bobby", portrait: "wave-1" } });
    expect(s.contacts.find((c) => c.short === bob.short)).toMatchObject({ name: "Bobby", portrait: "wave-1" });
    s = applyEvent(s, { type: "contact.removed", contact: bob });
    expect(applyEvent(s, { type: "contact.updated", contact: bob }).contacts.some((c) => c.short === bob.short)).toBe(false);
    expect(s.contacts.map((c) => c.short)).toEqual([alice.short]);
    expect(s.selected).toBeNull();
  });

  it("keeps events that arrived while history loaded", () => {
    let s = applyEvent(emptyState(), { type: "chat.message", message: msg("live", 30) });
    s = mergeHistory(s, alice.short, [msg("old", 10)]);
    expect(s.history[alice.short].map((m) => m.id)).toEqual(["old", "live"]);
    expect(s.loaded[alice.short]).toBe(true);
    // The node's history is in order of arrival already, and stays so.
    let o = applyEvent(emptyState(), { type: "chat.message", message: msg("live", 30) });
    o = mergeHistory(o, alice.short, [msg("from2100", Date.UTC(2100, 0)), msg("old", 10), msg("live", 30)]);
    expect(o.history[alice.short].map((m) => m.id)).toEqual(["from2100", "old", "live"]);
  });

  it("takes only this contact's messages, each once, whatever the node answers", () => {
    const again = { ...msg("a", 10), text: "twice" };
    let s = mergeHistory(emptyState(), alice.short, [msg("a", 10), again, { ...msg("x", 5), contact: bob.short }, null as never, msg("b", 20)]);
    expect(s.history[alice.short].map((m) => m.id)).toEqual(["a", "b"]);
    expect(s.history[alice.short][0].text).not.toBe("twice");
    expect(s.history[bob.short]).toBeUndefined();
    s = applyEvent(s, { type: "chat.state", message: msg("b", 20, { state: "delivered" }) });
    s = mergeHistory(s, alice.short, [{ ...msg("x", 5), contact: bob.short }, msg("b", 20), msg("b", 20)]);
    expect(s.history[alice.short].map((m) => [m.id, m.state])).toEqual([["b", "delivered"], ["a", "received"]]);
    for (const bad of [null, undefined, {}, "x"]) expect(mergeHistory(s, alice.short, bad as never).history[alice.short]).toHaveLength(2);
  });

  it("puts older pages before what is shown, and knows when there are no more", () => {
    let s = mergeHistory(emptyState(), alice.short, [msg("c", 30), msg("d", 40)], true);
    expect(s.older[alice.short]).toBe("more");
    s = applyEvent(s, { type: "chat.message", message: msg("e", 50) });
    // The page overlaps (a message was deleted elsewhere): what is shown is newer than the page.
    s = applyEvent(s, { type: "chat.state", message: msg("c", 30, { state: "delivered" }) });
    s = mergeHistory(s, alice.short, [msg("a", 10), msg("b", 20), msg("c", 30)], false);
    expect(s.history[alice.short].map((m) => [m.id, m.state])).toEqual([["a", "received"], ["b", "received"], ["c", "delivered"], ["d", "received"], ["e", "received"]]);
    expect(s.older[alice.short]).toBe("end");
    expect(removeContact(s, alice.short).older).toEqual({});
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

  it("learns the contact of a small incoming file only when it is done, then leaves it to the file item", () => {
    const t = "1111111111111111";
    let s = applyEvent(emptyState(), { type: "file.progress", transfer: t, direction: "in", done: 1, total: 2 });
    expect(transfersFor(s, alice.short)).toHaveLength(0);
    s = applyEvent(s, { type: "file.done", transfer: t, direction: "in", short: alice.short, name: "x.txt", size: 2 });
    expect(s.transfers[t]).toMatchObject({ short: alice.short, status: "done" });
    expect(transfersFor(s, alice.short)).toHaveLength(0); // the chat.message file item shows it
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
    // The failed send "b" is a file item with Retry; only the send that never became one stays in the list.
    expect(transfersFor(s, bob.short).map((x) => [x.name, x.status, x.error])).toEqual([["c", "failed", "transfer failed"]]);
    // Dismissing removes failed transfers and ignores active or offered ones.
    const errId = transfersFor(s, bob.short)[0].id;
    s = dismissTransfer(s, errId);
    expect(transfersFor(s, bob.short)).toHaveLength(0);
    s = applyEvent(s, { type: "file.offer", transfer: "4444444444444444", short: alice.short, name: "keep.zip", size: 1 });
    expect(dismissTransfer(s, "4444444444444444")).toBe(s);
  });

  it("flags executable, script and installer filenames for extra caution", () => {
    for (const ext of ["exe", "msi", "bat", "cmd", "com", "scr", "ps1", "vbs", "sh", "appimage", "apk", "dmg", "pkg", "deb", "rpm", "jar", "run", "desktop", "lnk", "pif", "hta", "js", "wsf", "msix", "reg", "py", "command", "flatpakref", "iso", "docm"]) {
      expect(isExecutableName(`file.${ext}`), ext).toBe(true);
      expect(isExecutableName(`FILE.${ext.toUpperCase()} `), ext.toUpperCase()).toBe(true);
    }
    expect(isExecutableName("invoice.pdf.exe")).toBe(true);
    // Windows drops dots and spaces at the end; what can't be seen doesn't change what it is.
    for (const sly of ["a.exe.", "a.exe. .", "a.exe\u200b", "a.exe\u00a0", "a.e\u00adxe"]) expect(isExecutableName(sly), JSON.stringify(sly)).toBe(true);
    for (const safe of ["photo.png", "holiday.zip", "notes.pdf", "shell.txt", "readme", "exe"]) {
      expect(isExecutableName(safe), safe).toBe(false);
    }
  });

  it("links a sending file item to its progress", () => {
    const t = "3333333333333333";
    const item = msg("f", 1, { outgoing: true, state: "sending", file: { name: "a.png", size: 10, mime: "image/png", transfer: t } });
    let s = applyEvent(emptyState(), { type: "chat.sent", message: item });
    expect(progressOf(s, item)).toBeUndefined();
    s = applyEvent(s, { type: "file.progress", transfer: t, direction: "out", done: 4, total: 10 });
    expect(progressOf(s, item)).toMatchObject({ done: 4, size: 10, status: "active" });
    expect(progressOf(s, { ...item, state: "delivered" })).toBeUndefined();
    expect(mediaURL(item)).toBe(`/media/${item.contact}/${item.id}`);
  });

  it("marks the node stopped", () => {
    expect(applyEvent(emptyState(), { type: "node.stopped", error: "gone" }).stopped).toBe("gone");
  });

  it("syncs unread counts and deleted messages from node events", () => {
    let s = applyEvent(emptyState(), { type: "chat.message", message: msg("m1", 1), unread: 3 });
    expect(s.unread[alice.short]).toBe(3);
    s = applyEvent(s, { type: "chat.read", short: alice.short, unread: 0 });
    expect(s.unread[alice.short]).toBeUndefined();
    s = applyEvent(s, { type: "chat.message", message: msg("m2", 2), unread: 2 });
    s = applyEvent(s, { type: "chat.deleted", short: alice.short, id: "m2", unread: 1 });
    expect(s.history[alice.short].map((m) => m.id)).toEqual(["m1"]);
    expect(s.unread[alice.short]).toBe(1);
    s = applyEvent(s, { type: "chat.deleted", short: alice.short, id: "m1", unread: 0 });
    expect(s.history[alice.short]).toEqual([]);
    expect(s.unread[alice.short]).toBeUndefined();
  });

  it("says why a message waits for someone who is online", () => {
    for (const state of ["pending", "waiting"]) {
      expect(stateLabel(msg("x", 1, { outgoing: true, state }), "Alice", true)).toBe("Waiting to be sent");
      expect(stateLabel(msg("x", 1, { outgoing: true, state }), "Alice", false)).toBe("Waiting for Alice to come online");
    }
  });

  it("counts a message in the open conversation when nobody looks", () => {
    let s = select(emptyState(), alice.short);
    s = applyEvent(s, { type: "chat.message", message: msg("m1", 1), unread: 1 }, true);
    expect(s.unread[alice.short]).toBeUndefined();
    s = applyEvent(s, { type: "chat.message", message: msg("m2", 2), unread: 2 }, false);
    expect(s.unread[alice.short]).toBe(2);
    expect(s.selected).toBe(alice.short);
  });

  it("explains pending instead of showing an error", () => {
    expect(stateLabel(msg("x", 1, { outgoing: true, state: "pending" }), "Alice")).toBe("Waiting for Alice to come online");
    expect(stateLabel(msg("x", 1), "Alice")).toBe("");
    expect(stateLabel(msg("x", 1, { outgoing: true, state: "failed" }), "Alice")).toBe("Not sent");
    expect(stateLabel(msg("x", 1, { outgoing: true, state: "waiting" }), "Alice")).toBe("Waiting for Alice to come online");
    expect(stateLabel(msg("x", 1, { outgoing: true, state: "weird" }), "Alice")).toBe("");
    const file = { name: "a", size: 1, mime: "" };
    expect(stateLabel(msg("x", 1, { outgoing: true, state: "delivered", file }), "Alice")).toBe("Sent");
  });
});

describe("why messages wait", () => {
  const out = (id: string, state: string, more: Partial<Message> = {}) => msg(id, 1, { outgoing: true, state, ...more });

  it("says it once, from what the node reports", () => {
    const two = [out("1", "pending"), out("2", "waiting", { file: { name: "a", size: 1, mime: "" } })];
    expect(waitingNote(two, "Sam", false)).toBe("2 messages wait for Sam to come online. Beluga keeps trying while it is open.");
    expect(waitingNote(two.slice(1), "Sam", false)).toBe("1 message waits for Sam to come online. Beluga keeps trying while it is open.");
    expect(waitingNote(two, "Sam", true)).toBe("Sam is online, but 2 messages didn't get through yet. Beluga keeps trying while it is open.");
    // Nothing is tried without the node, whatever it last said about Sam.
    expect(waitingNote(two, "Sam", true, true)).toBe("2 messages wait until you restart Beluga.");
  });

  it("is silent when nothing waits", () => {
    const settled = [msg("1", 1, { state: "pending" }), out("2", "delivered"), out("3", "failed"), out("4", "sending"), out("5", "pending", { deleted: true }), out("6", "new-state")];
    expect(waitingNote(settled, "Sam", false)).toBe("");
  });

  it("marks only states it knows", () => {
    expect(["Waiting to be sent", "Waiting for Sam to come online", "Delivered", "Sent", "Read", "Not sent", "Sending", ""].map(stateGlyph)).toEqual(["clock", "clock", "check", "check", "checks", "", "", ""]);
  });
});

describe("unreadPreview", () => {
  it("shows the newest message of a contact with unread ones, and only then", () => {
    let s = applyEvent(emptyState(), { type: "contact.added", contact: alice });
    s = applyEvent(s, { type: "chat.message", message: msg("1", 1, { text: "first" }) });
    s = applyEvent(s, { type: "chat.message", message: msg("2", 2, { text: "second\nline" }) });
    expect(unreadPreview(s, alice.short)).toBe("second line");
    expect(unreadPreview(select(s, alice.short), alice.short)).toBe("");
    // Counted before the app started: the text isn't here, so nothing is made up.
    expect(unreadPreview({ ...s, history: {} }, alice.short)).toBe("");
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

describe("displayName", () => {
  const short = "aaaa0000aaaa0000";
  it("is always something one can see", () => {
    for (const name of ["", "  ", "\u0301\u0302", "\u200b\u200d", "\u3164", "\u2800", "\u00ad\u115f", "\ufe0f\u20e3", "\u00a0\u0301", "\ufffc"]) expect(displayName({ name, short }), JSON.stringify(name)).toBe(short);
    for (const name of ["Bob", "é", "e\u0301", "\u0301a", "عمر", "नि", "🐳", "👩\u200d💻", "1", "-", "李"]) expect(displayName({ name, short })).toBe(name);
    expect(displayName({ name: " Bob ", short })).toBe("Bob");
  });
});
