// Web addresses in message text. A message is text from the network: it is cut into parts, and the page draws each part
// as a text node. Nothing is fetched, and only http and https ever become a link.

export interface Part {
  text: string;
  /** Set on a link: the address to open. */
  url?: string;
  /** The site that opens, as the browser reads the address. */
  host?: string;
  /** The words don't show plainly which site opens (letters of another alphabet, for example): show the host beside them. */
  odd?: boolean;
}

/** More links than this in one message stay plain text, so one message can't fill the page with controls. */
const MOST = 50;

// Up to a space, a quote, an angle bracket or any character nobody sees (those could turn or hide part of the address).
const address = /https?:\/\/[^\s<>"'`\p{C}\p{Default_Ignorable_Code_Point}]+/giu;
const letter = /[\p{L}\p{N}]/u;

/** An http(s) address that is safe to hand to the browser, in plain ASCII; "" for anything else. */
export function openable(raw: string): string {
  let u: URL;
  try {
    u = new URL(raw);
  } catch {
    return "";
  }
  // "https://bank.example@evil.example" opens evil.example: an address with a name in it is no link.
  if (!/^https?:$/.test(u.protocol) || !u.hostname || u.username || u.password) return "";
  // Valid in an address, but refused by the Wails call that opens the browser.
  return u.href.replace(/[;|`$\\]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);
}

/** Where the address ends: without the punctuation of the sentence around it, and without a bracket opened before it. */
function trimmed(s: string): string {
  const count = (c: string) => s.split(c).length - 1;
  const extra = { ")": count(")") - count("("), "]": count("]") - count("[") } as Record<string, number>;
  let end = s.length;
  for (; end > 0; end--) {
    const c = s[end - 1];
    if (c in extra) {
      if (extra[c]-- <= 0) break;
    } else if (!/[.,:;!?…]/.test(c)) break;
  }
  return s.slice(0, end);
}

/** The parts of a message, in order; joined, their texts are the message again. */
export function linkify(text: string): Part[] {
  if (!/:\/\//.test(text)) return [{ text }];
  const parts: Part[] = [];
  let at = 0;
  let links = 0;
  for (const m of text.matchAll(address)) {
    if (links === MOST) break;
    if (m.index > 0 && letter.test(text[m.index - 1])) continue; // "xhttps://": part of a word
    const shown = trimmed(m[0]);
    const url = openable(shown);
    if (!url) continue;
    const host = new URL(url).host;
    if (m.index > at) parts.push({ text: text.slice(at, m.index) });
    const typed = shown.replace(/^https?:\/\//i, "").toLowerCase();
    const next = typed.slice(host.length, host.length + 1);
    parts.push({ text: shown, url, host, odd: !typed.startsWith(host) || !(next === "" || /[/?#:]/.test(next)) });
    at = m.index + shown.length;
    links++;
  }
  if (at < text.length) parts.push({ text: text.slice(at) });
  return parts;
}
