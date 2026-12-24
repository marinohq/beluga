// Stands in for lib/node.ts: the real page and CSS with made-up data and no node, for what needs a browser but not two
// people. A test sets window.stub before the page loads and drives it through window.stub afterwards.
import type { Contact, Message, NodeEvent, Page, Pending } from "../../src/lib/chat";
import type { ProtectionActions, ProtectResult, UnlockResult } from "../../src/lib/protection";
import { defaults, type Nearby, type Save, type Settings } from "../../src/lib/settings";

export interface Stub {
  info?: Record<string, unknown>;
  addWaits?: boolean; // addContact: the friend's Beluga didn't answer
  pending?: Pending[];
  contacts?: Contact[];
  history?: Record<string, Message[]>;
  settings?: Partial<Settings>;
  /** Messages before "history", and how many come at once. */
  older?: Record<string, Message[]>;
  pageSize?: number;
  /** Older pages wait for this. */
  slow?: number;
  asked?: string[];
  /** The conversations that were marked as read. */
  read?: string[];
  /** Saves fail while set. */
  failing?: boolean;
  inviteUntil?: number;
  /** Bindings for the Protection card exist. */
  protect?: boolean;
  // Filled in by this module.
  emit?: (e: NodeEvent) => void;
  saved?: Save[];
  answered?: string[];
  copied?: string[];
  /** The links that would open in the browser. */
  opened?: string[];
  /** The answers the running protect and saveRecovery wait for. */
  protectCalls?: (string | undefined)[];
  answerProtect?: (r: ProtectResult) => void;
  answerRecovery?: (r: { code: string } | null) => void;
  unlockCalls?: (string | undefined)[];
  answerUnlock?: (r: UnlockResult, info?: Record<string, unknown>) => void;
  refuse?: (message: string) => void;
}
const w = window as unknown as { stub: Stub };
const stub: Stub = (w.stub ??= {});
stub.saved = [];
stub.copied = [];
stub.protectCalls = [];
stub.unlockCalls = [];

export interface Info {
  name: string;
  short: string;
  portrait?: string;
  picture?: string;
}
let me: Info = { name: "Alice", short: "aaaa0000aaaa0000", ...(stub.info as object) };
// Kept over reloads of the test's page, as desktop.toml is.
const KEY = "stub.settings";
let settingsNow: Settings = { ...defaults, onboarded: true, ...stub.settings, ...JSON.parse(sessionStorage.getItem(KEY) ?? "{}") };
let listener: (e: NodeEvent) => void = () => {};
stub.emit = (e) => listener(e);

export const info = async (): Promise<Info> => me;
const locked = () => (me as unknown as { protection?: string }).protection === "key_missing";
export async function contacts(): Promise<Contact[]> {
  if (locked()) throw new Error("the key is missing");
  return stub.contacts ?? [];
}
export async function history(short: string): Promise<Message[]> {
  if (stub.failing) throw new Error("The node is busy.");
  return stub.history?.[short] ?? [];
}
export const historyLimit = stub.older ? 1 : 1000;
export async function historyBefore(short: string, before: string): Promise<Page> {
  (stub.asked ??= []).push(before);
  await new Promise((r) => setTimeout(r, stub.slow ?? 30));
  if (stub.failing) throw new Error("The node is busy.");
  const all = [...(stub.older?.[short] ?? []), ...(stub.history?.[short] ?? [])];
  const end = all.findIndex((m) => m?.id === before);
  const from = Math.max(0, end - (stub.pageSize ?? 200));
  return { messages: all.slice(from, end), more: from > 0 };
}
export const markRead = async (short: string): Promise<void> => void (stub.read ??= []).push(short);
let seq = 0;
export const send = async (short: string, text: string, replyTo = ""): Promise<Message> => ({
  id: `sent-${++seq}`, contact: short, outgoing: true, text, sent_at_ms: Date.now(), state: "delivered", ...(replyTo ? { reply_to: replyTo } : {}),
});
const shown = (short: string, id: string): Message =>
  (stub.history?.[short] ?? []).find((m) => m.id === id) ?? { id, contact: short, outgoing: true, text: "", sent_at_ms: Date.now(), state: "delivered" };
export const react = async (short: string, id: string, emoji: string): Promise<Message> => ({ ...shown(short, id), reactions: emoji ? { mine: emoji } : null });
export const edit = async (short: string, id: string, text: string): Promise<Message> => ({ ...shown(short, id), text, edited: true });
export const deleteForBoth = async (short: string, id: string): Promise<Message> => ({ ...shown(short, id), text: "", deleted: true });
export const deleteHere = async (): Promise<void> => {};
let receiptsOn = false;
export const receipts = async (): Promise<{ on: boolean }> => ({ on: receiptsOn });
export const setReceipts = async (on: boolean): Promise<{ on: boolean }> => ({ on: (receiptsOn = on) });
export function onEvent(fn: (e: NodeEvent) => void): () => void {
  listener = fn;
  return () => (listener = () => {});
}
export const errorText = (e: unknown): string => (e && typeof e === "object" && "message" in e ? String(e.message) : String(e));

const pixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
export interface Invite {
  uri: string;
  qr: string;
  expires_at_ms: number;
}
export interface Safety {
  short: string;
  name: string;
  groups: string[];
  verified: boolean;
  qr: string;
}
export const createInvite = async (): Promise<Invite> => ({ uri: "beluga://invite/" + "x".repeat(180), qr: pixel, expires_at_ms: stub.inviteUntil ?? Date.now() + 864e5 });
export const addContact = async (_: string, name: string): Promise<{ contact?: Contact; waiting: boolean }> =>
  stub.addWaits ? { waiting: true } : { contact: { node_id: "n", short: "cccc0000cccc0000", name: name || "Carol", verified: false, online: true }, waiting: false };
export const pending = async () => stub.pending ?? [];
export const cancelPending = async (): Promise<void> => {};
export const safety = async (short: string): Promise<Safety> => ({ short, name: "", groups: Array.from({ length: 12 }, (_, i) => String(10000 + i * 311)), verified: false, qr: pixel });
const find = (short: string) => stub.contacts!.find((c) => c.short === short)!;
export const setVerified = async (short: string, verified: boolean): Promise<Contact> => ({ ...find(short), verified });
export const removeContact = async (): Promise<void> => {};
export const renameContact = async (short: string, name: string): Promise<Contact> => ({ ...find(short), name });
export async function copy(text: string): Promise<boolean> {
  stub.copied!.push(text);
  return true;
}
export const copySecret = copy;
export const openLink = async (url: string): Promise<void> => void (stub.opened ??= []).push(url);
export const pickAndSend = async (): Promise<void> => {};
export async function acceptFile(id: string, accept: boolean): Promise<void> {
  if (stub.failing) throw new Error("The disk is full.");
  (stub.answered ??= []).push(`${id} ${accept ? "yes" : "no"}`);
}
export const showDownload = async (): Promise<void> => {};
export const showFile = async (): Promise<void> => {};
export const retryFile = async (): Promise<void> => {};
export const setUnread = async (): Promise<void> => {};
export const setName = async (name: string): Promise<Info> => (me = { ...me, name });
export const setPortrait = async (portrait: string): Promise<Info> => (me = { ...me, portrait, picture: "" });
export const pickPicture = async (): Promise<Info> => me;
export const nearby = async (): Promise<Nearby> => ({ on: false, available: true });
export const setNearby = async (on: boolean): Promise<Nearby> => ({ on, available: true });

export const settings = async (): Promise<Settings> => settingsNow;
export async function saveSettings(s: Save): Promise<Settings> {
  if (stub.failing) throw new Error("The disk is full.");
  stub.saved!.push(structuredClone(s));
  const custom = settingsNow.custom.filter((c) => c.id !== s.saveTheme?.id && c.id !== s.deleteTheme);
  settingsNow = { ...settingsNow, ...s.change, custom: s.saveTheme ? [...custom, s.saveTheme] : custom };
  sessionStorage.setItem(KEY, JSON.stringify(settingsNow));
  return settingsNow;
}

const wait = <T>(give: (answer: (v: T) => void) => void) =>
  new Promise<T>((resolve, reject) => {
    stub.refuse = (m) => reject(new Error(m));
    give(resolve);
  });
export const protectionActions: ProtectionActions = stub.protect
  ? {
      unlock: (pass) => (
        stub.unlockCalls!.push(pass),
        wait<UnlockResult>((a) => (stub.answerUnlock = (r, i) => (i && (me = { ...me, ...i }), a(r))))
      ),
      protect: (pass) => (stub.protectCalls!.push(pass), wait<ProtectResult>((a) => (stub.answerProtect = a))),
      saveRecovery: () => wait<{ code: string } | null>((a) => (stub.answerRecovery = a)),
    }
  : {};

// For tests of every look: the app's own functions, so nothing is set that the app couldn't set.
import { applyTheme, themes } from "../../src/lib/themes";
import { applyWallpaper, wallpapers } from "../../src/lib/wallpaper";
Object.assign(stub, {
  looks: () => ({ themes: themes.map((t) => t.id), wallpapers: wallpapers.map((x) => x.id) }),
  look(theme: string, wallpaper = "none") {
    const t = themes.find((x) => x.id === theme)!;
    applyTheme(t);
    applyWallpaper(wallpaper, t);
  },
});
