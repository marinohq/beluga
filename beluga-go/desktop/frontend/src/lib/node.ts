// The only module that talks to the Go side: the bound methods and the event stream.
import { Browser, Clipboard, Events } from "@wailsio/runtime";
import * as Beluga from "../../bindings/github.com/marinohq/beluga/beluga-go/desktop/beluga.js";
import { BelugaEvent } from "../../bindings/events/index.js";
import type { Contact, Message, NodeEvent, Page, Pending } from "./chat";
import { openable } from "./links";
import { readProtection, type ProtectionActions, type ProtectResult, type UnlockResult } from "./protection";
import { SettingsStore, type Nearby, type Save, type Settings } from "./settings";
import type { Update } from "./update";

export interface Info {
  name: string;
  short: string;
  protection?: string;
  keyring_available?: boolean;
  backup_made?: boolean;
  portrait?: string;
  picture?: string;
}

export const info = (): Promise<Info> => Beluga.Info();
export const contacts = (): Promise<Contact[]> => Beluga.Contacts();
export const history = (short: string): Promise<Message[]> => Beluga.History(short);
/** How many messages history() loads at most (client.HistoryLimit): that many means there may be older ones. */
export const historyLimit = 1000;
/** The messages before the one with that ID. */
export const historyBefore = (short: string, before: string): Promise<Page> => Beluga.HistoryBefore(short, before);
export const markRead = (short: string): Promise<void> => Beluga.MarkRead(short);
export const send = (short: string, text: string, replyTo = ""): Promise<Message> =>
  replyTo ? Beluga.Reply(short, text, replyTo) : Beluga.Send(short, text);
// The conversation log (chat 0.3): reactions, edits, deletes for both, read receipts.
export const react = (short: string, id: string, emoji: string): Promise<Message> => Beluga.React(short, id, emoji);
export const edit = (short: string, id: string, text: string): Promise<Message> => Beluga.Edit(short, id, text);
export const deleteForBoth = (short: string, id: string): Promise<Message> => Beluga.DeleteForBoth(short, id);
export const deleteHere = (short: string, id: string): Promise<void> => Beluga.DeleteMessage(short, id);
/** Whether a newer Beluga is out (the node asks GitHub, through Tor when it runs). */
export const checkUpdate = (): Promise<Update> => Beluga.CheckUpdate() as Promise<Update>;
/** Opens a release page or file in the browser; the Go side refuses any other address. */
export const openRelease = (url: string): Promise<void> => Beluga.OpenRelease(url);
/** The place for tracker stripping: the Go side's cleaned address goes in here, for every link that is opened. */
const cleanURL = async (url: string): Promise<string> => url;
/** Opens a link of a message in the user's browser. Never in this window, and only http and https. */
export async function openLink(url: string): Promise<void> {
  const clean = openable(await cleanURL(url));
  if (!clean) throw new Error("This link can't be opened.");
  await Browser.OpenURL(clean);
}
export const receipts = (): Promise<{ on: boolean }> => Beluga.Receipts();
export const setReceipts = (on: boolean): Promise<{ on: boolean }> => Beluga.SetReceipts(on);

/** Calls fn for every node event; returns the unsubscribe function. */
export function onEvent(fn: (e: NodeEvent) => void): () => void {
  return Events.On(BelugaEvent, (ev) => fn(ev.data as NodeEvent));
}

/** Errors from the Go side arrive as objects with a message; show only that. */
export function errorText(err: unknown): string {
  if (err && typeof err === "object" && "message" in err) return String((err as { message: unknown }).message);
  return String(err);
}

// G2: first contact.
export interface Invite {
  uri: string;
  qr: string; // PNG data URL
  expires_at_ms: number;
}
export interface Safety {
  short: string;
  name: string;
  groups: string[];
  verified: boolean;
  qr: string; // the same digits as a QR code (PNG data URL)
}
export const createInvite = (): Promise<Invite> => Beluga.CreateInvite();
/** The new contact, or waiting: the friend's Beluga didn't answer and the node keeps trying until the invite expires. */
export interface Added {
  contact?: Contact | null;
  waiting: boolean;
}
export const addContact = (uri: string, name: string): Promise<Added> => Beluga.AddContact(uri, name);
export const pending = (): Promise<Pending[]> => Beluga.Pending();
export const cancelPending = (short: string): Promise<void> => Beluga.CancelPending(short);
export const safety = (short: string): Promise<Safety> => Beluga.Safety(short);
export const setVerified = (short: string, v: boolean): Promise<Contact> => Beluga.SetVerified(short, v);
export const removeContact = (short: string): Promise<void> => Beluga.RemoveContact(short);

/**
 * Copies text and says whether it worked. Wails' SetText resolves even when the copy failed (server mode, some
 * desktops), so the result is read back; the browser clipboard is the fallback.
 */
export async function copy(text: string): Promise<boolean> {
  try {
    await Clipboard.SetText(text);
    if ((await Clipboard.Text()) === text) return true;
  } catch {
    // fall through to the browser API
  }
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

/**
 * Copies something nobody else should read. The browser's clipboard first, with no read-back: the text then passes
 * through none of Wails' calls.
 */
export async function copySecret(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return copy(text);
  }
}

// G3: files and the tray.
export const pickAndSend = (short: string): Promise<void> => Beluga.PickAndSend(short);
export const acceptFile = (transfer: string, accept: boolean): Promise<void> => Beluga.AcceptFile(transfer, accept);
export const showDownload = (transfer: string): Promise<void> => Beluga.ShowDownload(transfer);
export const showFile = (short: string, id: string): Promise<void> => Beluga.ShowFile(short, id);
export const retryFile = (short: string, id: string): Promise<void> => Beluga.RetryFile(short, id);
export const setUnread = (n: number): Promise<void> => Beluga.SetUnread(n);

// G4: first run, the Nearby switch, local names, appearance.
export const setName = (name: string): Promise<Info> => Beluga.SetName(name);
/** Makes a drawn Balu ("wave-3") your picture; "" goes back to the one drawn from your ID. */
export const setPortrait = (portrait: string): Promise<Info> => Beluga.SetPortrait(portrait);
/** Opens the file dialog for a photo of yours and makes it your picture (unchanged if cancelled). */
export const pickPicture = (): Promise<Info> => Beluga.PickPicture();
export const renameContact = (short: string, name: string): Promise<Contact> => Beluga.RenameContact(short, name);
export const nearby = (): Promise<Nearby> => Beluga.Nearby();
export const setNearby = (on: boolean): Promise<Nearby> => Beluga.SetNearby(on);
const settingsStore = new SettingsStore({
  read: () => Beluga.Settings() as Promise<Settings>,
  write: (r) => Beluga.SaveSettings(r as unknown as Parameters<typeof Beluga.SaveSettings>[0]) as Promise<Settings>,
});
export const settings = (): Promise<Settings> => settingsStore.load();
export const saveSettings = (s: Save): Promise<Settings> => settingsStore.save(s);

// "Protect this computer", recovery file and unlocking locked messages (Settings > Protection / Locked screen).
export const protectionActions: ProtectionActions = {
  async protect(passphrase?: string): Promise<ProtectResult> {
    const r = await Beluga.Protect(passphrase ?? "");
    if (r.ok) {
      const fresh = await Beluga.Info().then(readProtection).catch(() => null);
      if (fresh) return { ok: true, protection: fresh };
      const state = r.protection === "keyring" || r.protection === "passphrase" ? r.protection : "passphrase";
      return { ok: true, protection: { state, backupMade: false } };
    }
    if (r.needs_passphrase) return { ok: false, needsPassphrase: true };
    return { ok: false, message: r.message || "Could not protect this computer.", unchanged: !!r.unchanged };
  },
  async saveRecovery(): Promise<{ code: string } | null> {
    const r = await Beluga.SaveRecovery();
    return r && r.code ? { code: r.code } : null;
  },
  async unlock(passphrase?: string): Promise<UnlockResult> {
    try {
      const r = await Beluga.Unlock(passphrase ?? "");
      if (r.ok) return { ok: true };
      if (r.locked) return { ok: false, locked: true };
      return { ok: false, locked: false, message: r.message || "The node didn't start." };
    } catch (e) {
      return { ok: false, locked: false, message: errorText(e) };
    }
  },
};
