// Chat state and how node events change it. Pure functions, no Wails imports, so Vitest tests them directly.
// The shapes mirror internal/client (Contact, Message) and internal/desktop (Event).

export interface Contact {
  node_id: string;
  short: string;
  name: string;
  verified: boolean;
  online: boolean;
}

export interface Message {
  id: string;
  contact: string;
  outgoing: boolean;
  text: string;
  sent_at_ms: number;
  state: string;
}

export interface NodeEvent {
  type: string;
  contact?: Contact | null;
  short?: string;
  online?: boolean;
  message?: Message | null;
  name?: string;
  error?: string;
}

export interface ChatState {
  contacts: Contact[];
  history: Record<string, Message[]>; // by contact short ID, oldest first
  loaded: Record<string, boolean>; // history fetched from the node
  unread: Record<string, number>;
  selected: string | null;
  stopped: string | null; // why the node went away
}

export function emptyState(): ChatState {
  return { contacts: [], history: {}, loaded: {}, unread: {}, selected: null, stopped: null };
}

/** Contacts sorted for the sidebar: online first, then by name. */
export function sortContacts(cs: Contact[]): Contact[] {
  return [...cs].sort(
    (a, b) => Number(b.online) - Number(a.online) || displayName(a).localeCompare(displayName(b)),
  );
}

export function displayName(c: Contact): string {
  return c.name.trim() || c.short;
}

/** Adds or replaces a message by ID, keeping the list ordered by send time. */
export function upsertMessage(list: Message[], m: Message): Message[] {
  const i = list.findIndex((x) => x.id === m.id);
  if (i >= 0) {
    const out = [...list];
    out[i] = m;
    return out;
  }
  const out = [...list, m];
  if (list.length > 0 && list[list.length - 1].sent_at_ms > m.sent_at_ms) {
    out.sort((a, b) => a.sent_at_ms - b.sent_at_ms);
  }
  return out;
}

/** Applies one node event and returns the new state (the input is not changed). */
export function applyEvent(s: ChatState, e: NodeEvent): ChatState {
  switch (e.type) {
    case "contact.added":
      return e.contact ? upsertContact(s, e.contact) : s;
    case "contact.removed":
      return e.contact ? removeContact(s, e.contact.short) : s;
    case "contact.presence":
      return {
        ...s,
        contacts: s.contacts.map((c) => (c.short === e.short ? { ...c, online: !!e.online } : c)),
      };
    case "chat.message":
    case "chat.sent":
    case "chat.state": {
      const m = e.message;
      if (!m) return s;
      const next = { ...s, history: { ...s.history, [m.contact]: upsertMessage(s.history[m.contact] ?? [], m) } };
      if (e.type === "chat.message" && m.contact !== s.selected) {
        next.unread = { ...s.unread, [m.contact]: (s.unread[m.contact] ?? 0) + 1 };
      }
      return next;
    }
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
  return {
    ...s,
    contacts: s.contacts.filter((x) => x.short !== short),
    history,
    unread,
    loaded,
    selected: s.selected === short ? null : s.selected,
  };
}

/** Selecting a conversation marks it read. */
export function select(s: ChatState, short: string): ChatState {
  const { [short]: _u, ...unread } = s.unread;
  return { ...s, selected: short, unread };
}

/** Merges history fetched from the node with messages that arrived as events meanwhile. */
export function mergeHistory(s: ChatState, short: string, fetched: Message[]): ChatState {
  let list = fetched;
  for (const m of s.history[short] ?? []) list = upsertMessage(list, m);
  return { ...s, history: { ...s.history, [short]: list }, loaded: { ...s.loaded, [short]: true } };
}

/** The words under a message bubble. Pending is normal in Beluga, so it is explained, not shown as an error. */
export function stateLabel(m: Message, contactName: string): string {
  if (!m.outgoing) return "";
  switch (m.state) {
    case "delivered":
      return "Delivered";
    case "pending":
      return `Waiting for ${contactName} to come online`;
    default:
      return m.state;
  }
}
