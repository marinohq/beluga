// The only module that talks to the Go side: the four bound methods and the event stream.
import { Clipboard, Events } from "@wailsio/runtime";
import * as Beluga from "../../bindings/github.com/marino/beluga/beluga-go/desktop/beluga.js";
import { BelugaEvent } from "../../bindings/events/index.js";
import type { Contact, Message, NodeEvent } from "./chat";

export interface Info {
  name: string;
  short: string;
}

export const info = (): Promise<Info> => Beluga.Info();
export const contacts = (): Promise<Contact[]> => Beluga.Contacts();
export const history = (short: string): Promise<Message[]> => Beluga.History(short);
export const send = (short: string, text: string): Promise<Message> => Beluga.Send(short, text);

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
}
export const createInvite = (): Promise<Invite> => Beluga.CreateInvite();
export const addContact = (uri: string, name: string): Promise<Contact> => Beluga.AddContact(uri, name);
export const safety = (short: string): Promise<Safety> => Beluga.Safety(short);
export const setVerified = (short: string, v: boolean): Promise<Contact> => Beluga.SetVerified(short, v);
export const removeContact = (short: string): Promise<void> => Beluga.RemoveContact(short);

/** Copies text with the desktop clipboard; the browser API is the fallback (dev server, tests). */
export async function copy(text: string): Promise<void> {
  try {
    await Clipboard.SetText(text);
  } catch {
    await navigator.clipboard.writeText(text);
  }
}
