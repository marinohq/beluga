// Chat state and how node events change it. Pure functions, no Wails imports, so Vitest tests them directly.
// The shapes mirror internal/client (Contact, Message) and internal/desktop (Event).

export interface Contact {
  node_id: string;
  short: string;
  name: string;
  verified: boolean;
  online: boolean;
  unread?: number;
  /** A drawn Balu the contact chose ("wave-3"), or "". */
  portrait?: string;
  /** The hash of the contact's own picture, or "". */
  picture?: string;
}

export interface Message {
  id: string;
  contact: string;
  outgoing: boolean;
  text: string;
  sent_at_ms: number;
  state: string;
  file?: FileItem | null;
  // The conversation log (chat 0.3); absent on messages from older nodes.
  reply_to?: string;
  sticker?: { pack: number; index: number } | null;
  edited?: boolean;
  deleted?: boolean;
  reactions?: { mine?: string; theirs?: string } | null;
  lamport?: number;
}

/** The reactions anyone may pick from a menu; any other emoji a contact sends still shows. */
export const QUICK_REACTIONS = ["👍", "❤️", "😂", "😮", "😢", "🙏"];

/** The attachment of a file item (local-api.md). The page never sees its path; it names it by contact + ID. */
export interface FileItem {
  name: string;
  size: number;
  mime: string;
  transfer?: string;
  image?: boolean; // the Go side checked it can be shown inline at mediaURL()
  video?: boolean; // the Go side checked it can be played inline at mediaURL(), on a click
}

/** Where the webview loads a file item's picture (desktop.Service.Media). */
export function mediaURL(m: Message): string {
  return `/media/${m.contact}/${m.id}`;
}

export interface NodeEvent {
  type: string;
  contact?: Contact | null;
  short?: string;
  online?: boolean;
  message?: Message | null;
  id?: string;
  unread?: number;
  name?: string;
  error?: string;
  transfer?: string;
  direction?: string;
  from?: string;
  size?: number;
  done?: number;
  total?: number;
  saved?: boolean;
  lamport?: number; // chat.read_by
  kind?: string; // chat.too_old: react, edit, delete or read
  pending?: Pending[]; // contact.pending: absent when the list is empty
}

/** An invite the node keeps trying because the friend's Beluga didn't answer yet (Go node only). */
export interface Pending {
  short: string; // the inviter's
  name: string; // the name the user gave, "" for none
  since_ms: number;
  expires_ms: number;
}

/** A file on its way, in either direction. "offered": an incoming file waits for Accept/Decline. */
export interface Transfer {
  id: string; // the node's transfer ID; "err-…" for a send that never started
  short: string; // the contact; "" until known (small incoming files name it only when done)
  direction: "in" | "out";
  name: string;
  size: number;
  done: number;
  status: "offered" | "active" | "done" | "failed";
  saved: boolean; // received and on disk: "Show in folder" works
  error: string;
  at: number; // when it started, for ordering
}

/** Messages before the ones shown: there are more, they are on their way, loading them failed, or that was all. */
export type Older = "more" | "loading" | "failed" | "end";

/** Part of a conversation, oldest first; more: there are older ones. */
export interface Page {
  messages: Message[];
  more: boolean;
}

export interface ChatState {
  contacts: Contact[];
  pending: Pending[]; // invites the node keeps trying, oldest first
  history: Record<string, Message[]>; // by contact short ID, oldest first
  loaded: Record<string, boolean>; // history fetched from the node
  older: Record<string, Older>; // what is before it
  unread: Record<string, number>;
  selected: string | null;
  stopped: string | null; // why the node went away
  transfers: Record<string, Transfer>;
  readBy: Record<string, number>; // how far each contact read (read receipts, both sides on)
  tooOld: Record<string, boolean>; // the contact's Beluga can't take reactions, edits and deletes
}

export function emptyState(): ChatState {
  return {
    contacts: [],
    pending: [],
    history: {},
    loaded: {},
    older: {},
    unread: {},
    selected: null,
    stopped: null,
    transfers: {},
    readBy: {},
    tooOld: {},
  };
}

/**
 * Transfers with one contact that have no bubble of their own, offers first, then oldest first: offers, incoming
 * files still arriving or that broke, and sends that never started (file.error). Everything else is a file item in
 * the conversation, which shows its own progress.
 */
export function transfersFor(s: ChatState, short: string): Transfer[] {
  return Object.values(s.transfers)
    .filter((t) => t.short === short)
    .filter((t) => t.status === "offered" || (t.direction === "in" && t.status !== "done") || t.id.startsWith("err-"))
    .sort((a, b) => Number(b.status === "offered") - Number(a.status === "offered") || a.at - b.at);
}

/** Total unread across contacts (tray tooltip). */
export function totalUnread(s: ChatState): number {
  return Object.values(s.unread).reduce((a, b) => a + b, 0);
}

let errSeq = 0;

function fileEvent(s: ChatState, e: NodeEvent): ChatState {
  const id = e.type === "file.error" ? `err-${++errSeq}` : (e.transfer ?? "");
  if (!id) return s;
  const old = s.transfers[id];
  const t: Transfer = old
    ? { ...old }
    : {
        id,
        short: e.short ?? "",
        direction: e.direction === "out" ? "out" : "in",
        name: e.name || "file",
        size: e.size ?? 0,
        done: 0,
        status: "active",
        saved: false,
        error: "",
        at: Date.now(),
      };
  if (e.short) t.short = e.short;
  if (e.name) t.name = e.name;
  if (e.size) t.size = e.size;
  switch (e.type) {
    case "file.offer":
      t.status = "offered";
      t.direction = "in";
      break;
    case "file.started":
      t.status = "active";
      break;
    case "file.progress":
      if (t.status === "offered") t.status = "active";
      t.done = e.done ?? t.done;
      if (e.total) t.size = e.total;
      break;
    case "file.done":
      t.status = "done";
      t.done = t.size;
      t.saved = !!e.saved;
      break;
    case "file.failed":
      t.status = "failed";
      break;
    case "file.error":
      t.status = "failed";
      t.direction = "out";
      t.error = e.error ?? "";
      break;
  }
  let next = { ...s, transfers: { ...s.transfers, [id]: t } };
  // An offer, or a file that arrived, counts as unread like a message.
  const arrived = (e.type === "file.offer" || (e.type === "file.done" && t.direction === "in")) && t.short;
  if (arrived && t.short !== s.selected) next = { ...next, unread: { ...s.unread, [t.short]: (s.unread[t.short] ?? 0) + 1 } };
  return next;
}

/** After the user answered an offer: accepted goes on as a transfer, declined disappears. */
export function answerOffer(s: ChatState, id: string, accept: boolean): ChatState {
  const t = s.transfers[id];
  if (!t) return s;
  if (!accept) {
    const { [id]: _t, ...transfers } = s.transfers;
    return { ...s, transfers };
  }
  return { ...s, transfers: { ...s.transfers, [id]: { ...t, status: "active" } } };
}

/** Dismisses a failed transfer banner above the composer. */
export function dismissTransfer(s: ChatState, id: string): ChatState {
  const t = s.transfers[id];
  if (!t || t.status !== "failed") return s;
  const { [id]: _t, ...transfers } = s.transfers;
  return { ...s, transfers };
}

// Programs, scripts, installers, disk images, and documents that can carry macros.
const EXECUTABLE_EXT =
  /\.(?:exe|msi|msix|msixbundle|appx|bat|cmd|com|scr|pif|cpl|lnk|hta|reg|ps1|psm1|vbs|vbe|js|jse|wsf|wsh|sh|bash|zsh|fish|command|app|desktop|appimage|flatpakref|flatpak|snap|apk|apkm|xapk|dmg|pkg|iso|img|deb|rpm|jar|run|py|pyw|pl|docm|xlsm|pptm)$/i;

/** Whether a filename has a program, script or installer extension that warrants extra caution on an offer. */
export function isExecutableName(name: string): boolean {
  // Windows drops dots and spaces at the end, and nobody sees an invisible character.
  return EXECUTABLE_EXT.test(name.replace(/\p{Default_Ignorable_Code_Point}/gu, "").replace(/[\s.]+$/u, ""));
}

/** Contacts sorted for the sidebar: online first, then by name. */
export function sortContacts(cs: Contact[]): Contact[] {
  return [...cs].sort(
    (a, b) => Number(b.online) - Number(a.online) || displayName(a).localeCompare(displayName(b)),
  );
}

// What draws nothing by itself: spaces, accents that sit on no letter, control and invisible characters.
const seen = /[^\p{M}\p{Z}\p{Cc}\p{Cf}\p{Co}\p{Cs}\p{Default_Ignorable_Code_Point}\ufffc\u2800\ufffd]/u;

/** The name, or the short ID when there is none or nobody could see it. */
export function displayName(c: Pick<Contact, "name" | "short">): string {
  return seen.test(c.name) ? c.name.trim() : c.short;
}

/**
 * Adds or replaces a message by ID. New ones go last: the node's history and its events are both in the order of arrival
 * here. Not by send time, which is the sender's clock: one message from 2100 would stay below everything for good.
 */
export function upsertMessage(list: Message[], m: Message): Message[] {
  const i = list.findIndex((x) => x.id === m.id);
  if (i >= 0) {
    const out = [...list];
    out[i] = m;
    return out;
  }
  return [...list, m];
}

/** Applies one node event and returns the new state (the input is not changed). */
/** [looked]: someone looks at the window, so what arrives in the open conversation is seen. */
export function applyEvent(s: ChatState, e: NodeEvent, looked = true): ChatState {
  switch (e.type) {
    case "contact.added":
      return e.contact ? upsertContact({ ...s, pending: s.pending.filter((p) => p.short !== e.contact?.short) }, e.contact) : s;
    case "contact.pending":
      return { ...s, pending: e.pending ?? [] };
    case "contact.add_failed":
      return { ...s, pending: s.pending.filter((p) => p.short !== e.short) };
    case "contact.removed":
      return e.contact ? removeContact(s, e.contact.short) : s;
    case "contact.updated": {
      // A new name or picture from the contact's profile: never brings back a contact removed meanwhile.
      const c = e.contact;
      return c && s.contacts.some((x) => x.short === c.short) ? upsertContact(s, c) : s;
    }
    case "contact.presence":
      return {
        ...s,
        contacts: s.contacts.map((c) => (c.short === e.short ? { ...c, online: !!e.online } : c)),
      };
    case "chat.updated": {
      // A reaction, edit or delete: the message changes in place, and is nothing new to read.
      const m = e.message;
      const list = m ? s.history[m.contact] : undefined;
      if (!m || !list?.some((x) => x.id === m.id)) return s;
      return { ...s, history: { ...s.history, [m.contact]: upsertMessage(list, m) } };
    }
    case "chat.read_by":
      if (!e.short || !e.lamport || e.lamport <= (s.readBy[e.short] ?? 0)) return s;
      return { ...s, readBy: { ...s.readBy, [e.short]: e.lamport } };
    case "chat.too_old":
      return e.short && e.kind !== "read" && !s.tooOld[e.short] ? { ...s, tooOld: { ...s.tooOld, [e.short]: true } } : s;
    case "chat.message":
    case "chat.sent":
    case "chat.state": {
      const m = e.message;
      if (!m) return s;
      const next = { ...s, history: { ...s.history, [m.contact]: upsertMessage(s.history[m.contact] ?? [], m) } };
      if (e.type === "chat.message" && (m.contact !== s.selected || !looked)) {
        const count = typeof e.unread === "number" && e.unread > 0 ? e.unread : (s.unread[m.contact] ?? 0) + 1;
        next.unread = { ...s.unread, [m.contact]: count };
      }
      return next;
    }
    case "chat.read": {
      if (!e.short) return s;
      const count = typeof e.unread === "number" && e.unread > 0 ? e.unread : 0;
      if (count > 0) return { ...s, unread: { ...s.unread, [e.short]: count } };
      const { [e.short]: _u, ...unread } = s.unread;
      return { ...s, unread };
    }
    case "chat.deleted": {
      if (!e.short || !e.id) return s;
      const prev = s.history[e.short];
      const history = prev ? { ...s.history, [e.short]: prev.filter((m) => m.id !== e.id) } : s.history;
      let unread = s.unread;
      if (typeof e.unread === "number") {
        if (e.unread > 0 && e.short !== s.selected) unread = { ...s.unread, [e.short]: e.unread };
        else {
          const { [e.short]: _u, ...rest } = s.unread;
          unread = rest;
        }
      }
      return { ...s, history, unread };
    }
    case "file.offer":
    case "file.started":
    case "file.progress":
    case "file.done":
    case "file.failed":
    case "file.error":
      return fileEvent(s, e);
    case "node.stopped":
      return { ...s, stopped: e.error || "the node stopped" };
    default:
      return s;
  }
}

/** Adds a contact or replaces it (after verify, or when contact.added repeats one we know). */
export function upsertContact(s: ChatState, c: Contact): ChatState {
  const i = s.contacts.findIndex((x) => x.short === c.short);
  if (i < 0) return { ...s, contacts: [...s.contacts, c] };
  const contacts = [...s.contacts];
  contacts[i] = { ...contacts[i], ...c };
  return { ...s, contacts };
}

/** Drops a contact and its conversation (contact.removed, or the user removed it here). */
export function removeContact(s: ChatState, short: string): ChatState {
  const { [short]: _h, ...history } = s.history;
  const { [short]: _u, ...unread } = s.unread;
  const { [short]: _l, ...loaded } = s.loaded;
  const { [short]: _o, ...older } = s.older;
  const { [short]: _r, ...readBy } = s.readBy;
  const { [short]: _t, ...tooOld } = s.tooOld;
  return {
    ...s,
    readBy,
    tooOld,
    contacts: s.contacts.filter((x) => x.short !== short),
    history,
    unread,
    loaded,
    older,
    selected: s.selected === short ? null : s.selected,
  };
}

/** Selecting a conversation marks it read. */
export function select(s: ChatState, short: string): ChatState {
  const { [short]: _u, ...unread } = s.unread;
  return { ...s, selected: short, unread };
}

/**
 * Merges history fetched from the node with messages that arrived as events meanwhile. [more]: there are older ones.
 * Used for older pages too: what was shown before wins, and comes after them.
 */
export function mergeHistory(s: ChatState, short: string, fetched: Message[], more = false): ChatState {
  const shown = s.history[short] ?? [];
  // Once each, and only this contact's: two rows with one ID would stop the list.
  const at = new Map<string, number>();
  const list: Message[] = [];
  for (const m of Array.isArray(fetched) ? fetched : []) if (m?.contact === short && !at.has(m.id)) at.set(m.id, list.push(m) - 1);
  for (const m of shown) {
    const i = at.get(m.id);
    if (i === undefined) list.push(m);
    else list[i] = m;
  }
  return { ...s, history: { ...s.history, [short]: list }, loaded: { ...s.loaded, [short]: true }, older: { ...s.older, [short]: more ? "more" : "end" } };
}

/** The words under a message bubble. Pending is normal in Beluga, so it is explained, not shown as an error. */
export function stateLabel(m: Message, contactName: string, online = false, readUpTo = 0): string {
  if (!m.outgoing) return "";
  switch (m.state) {
    case "read":
      return "Read";
    case "delivered":
      if (!m.file && m.lamport && m.lamport <= readUpTo) return "Read";
      return m.file ? "Sent" : "Delivered";
    case "pending":
    case "waiting":
      return online ? "Waiting to be sent" : `Waiting for ${contactName} to come online`;
    case "sending":
      return "Sending";
    case "failed":
      return "Not sent";
    default:
      return "";
  }
}

/**
 * Why messages wait, in one sentence, from what the node reports: the contact is away, or online without having
 * confirmed them, or the node itself is gone. "" when nothing waits.
 */
export function waitingNote(list: Message[], contactName: string, online: boolean, stopped = false): string {
  const n = list.filter((m) => m.outgoing && !m.deleted && (m.state === "pending" || m.state === "waiting")).length;
  if (!n) return "";
  const what = n === 1 ? "1 message" : `${n} messages`;
  const waits = n === 1 ? "waits" : "wait";
  if (stopped) return `${what} ${waits} until you restart Beluga.`;
  const why = online ? `${contactName} is online, but ${what} didn't get through yet.` : `${what} ${waits} for ${contactName} to come online.`;
  return `${why} Beluga keeps trying while it is open.`;
}

/** The glyph beside the delivery words; the words say the same. */
export function stateGlyph(label: string): string {
  if (label.startsWith("Waiting")) return "clock";
  if (label === "Delivered" || label === "Sent") return "check";
  return label === "Read" ? "checks" : "";
}

/** The newest message of a contact with unread ones, for the contact list; "" when it isn't known here (yet). */
export function unreadPreview(s: ChatState, short: string): string {
  if (!s.unread[short]) return "";
  const list = s.history[short] ?? [];
  for (let i = list.length - 1; i >= 0; i--) if (!list[i].outgoing) return preview(list[i]);
  return "";
}

/** The live transfer of a file item that is still sending, if its progress has arrived. */
export function progressOf(s: ChatState, m: Message): Transfer | undefined {
  const t = m.file?.transfer;
  return t && m.state === "sending" ? s.transfers[t] : undefined;
}

/** What a reply quotes: the start of the message it answers, or why it can't show it. */
export function quoteOf(list: Message[], id: string): { who: "you" | "them"; text: string } | null {
  if (!id) return null;
  const m = list.find((x) => x.id === id);
  if (!m) return { who: "them", text: "An earlier message" };
  return { who: m.outgoing ? "you" : "them", text: preview(m) };
}

/** One line for a message: its text, or what it is. */
export function preview(m: Message): string {
  if (m.deleted) return "Message deleted";
  if (m.sticker) return "Sticker";
  if (m.file) return m.file.name;
  const line = m.text.replace(/\s+/g, " ").trim();
  return line.length > 80 ? `${line.slice(0, 79)}…` : line;
}

/** What the user can do with a message here: only their own texts can be edited, only their own deleted for both. */
export function actionsFor(m: Message, tooOld = false): { reply: boolean; react: boolean; edit: boolean; deleteBoth: boolean } {
  const live = !m.deleted && m.state !== "sending";
  return {
    reply: live,
    react: live && !tooOld,
    edit: live && !tooOld && m.outgoing && !m.file && !m.sticker,
    deleteBoth: live && !tooOld && m.outgoing,
  };
}
